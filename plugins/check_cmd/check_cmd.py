#!/usr/bin/env python3
"""Эвристический анализатор команд.

Проверяет, не выходит ли операция записи/удаления за пределы
текущей директории. Это предпроверка, НЕ гарантия безопасности:
команду нельзя считать безопасной только по результату анализа.
"""
import json
import os
import re
import sys
import shlex
from pathlib import Path

READ_ONLY = {"ls", "cat", "head", "tail", "grep", "find", "which", "echo",
             "pwd", "whoami", "df", "du", "ps", "top", "wc", "sort", "uniq",
             "file", "stat", "tree", "less", "more", "basename", "dirname",
             "realpath", "readlink", "date", "uname", "id", "true", "false",
             ":", "test", "[", "cd"}

DELETE_OPS = {"rm", "rmdir", "unlink", "shred"}
WRITE_OPS = {"mv", "cp", "tee", "mkdir", "touch", "chmod", "chown", "ln",
             "install", "truncate", "mkfifo", "mknod", "rsync", "scp", "dd"}
WRITE_LIKE = DELETE_OPS | WRITE_OPS

# Все позиционные аргументы — цели (источник mv удаляется, tee пишет во все файлы)
ALL_ARGS_TARGETS = DELETE_OPS | {"mv", "tee", "mkdir", "touch", "chmod",
                                 "chown", "truncate", "mkfifo", "mknod"}
# Цель — только последний позиционный аргумент (источники только читаются)
LAST_ARG_TARGET = {"cp", "ln", "install", "rsync", "scp"}
# Перезаписывают файлы на месте — все аргументы являются целями
IN_PLACE = {"gzip", "gunzip", "bzip2", "bunzip2", "xz", "unxz", "zstd",
            "uncompress", "lz4"}
# Работают с сетью, но могут писать в файл через флаги
NET_TOOLS = {"curl", "wget"}
# Архиваторы: цель — каталог из -C/-d/--directory
ARCHIVERS = {"tar", "unzip", "zip", "7z", "unar", "lsar"}

WRAPPERS = {"sudo", "env", "time", "nice", "nohup", "command", "builtin",
            "exec", "stdbuf", "timeout", "xargs"}
# Опции обёрток, после которых идёт отдельное значение
OPT_WITH_VALUE = {"-u", "-g", "-h", "-p", "-C", "-T", "-U", "-r", "-n", "-s",
                  "-k", "-i", "-o", "-e", "--user", "--group", "--host",
                  "--prompt", "--chdir", "--role", "--type", "--adjustment",
                  "--signal", "--kill-after"}
# Опции самих команд, после которых идёт отдельное значение (не путь-цель)
CMD_VALUE_OPTS = {"-t", "--target-directory"}
# Обёртки, после опций которых идёт ещё один позиционный аргумент
WRAPPER_EXTRA_ARG = {"timeout"}

KEYWORDS = {"if", "then", "elif", "else", "fi", "for", "while", "until",
            "do", "done", "case", "esac", "select", "function", "time"}

CODE_EXEC = {"eval", "source", ".", "trap"}
SHELLS = {"sh", "bash", "zsh", "dash", "ksh", "fish"}

SEPARATORS = {";", "&&", "||", "|", "&", "(", ")"}
REDIRECT_RE = re.compile(r"^[<>&|]*[<>][<>&|]*$")
ASSIGN_RE = re.compile(r"^[A-Za-z_]\w*=")

RISK_RANK = {"safe": 0, "unknown": 1, "medium": 2, "high": 3}


def _tokenize(command):
    lex = shlex.shlex(command, posix=True, punctuation_chars="|&;<>()")
    lex.whitespace_split = True
    return list(lex)


def _split_statements(tokens):
    """Делит поток на statements по ; && || & ( ).

    Возвращает список (tokens, in_subshell): in_subshell=True для команд
    внутри скобок — их cd не влияет на внешний cwd.
    """
    statements, cur, depth = [], [], 0
    for tok in tokens:
        if tok in ("(", ")"):
            if cur:
                statements.append((cur, depth > 0))
                cur = []
            depth += 1 if tok == "(" else -1
            continue
        if tok in (";", "&&", "||", "&"):
            if cur:
                statements.append((cur, depth > 0))
                cur = []
            continue
        cur.append(tok)
    if cur:
        statements.append((cur, depth > 0))
    return statements


def _split_pipeline(tokens):
    parts, cur = [], []
    for tok in tokens:
        if tok == "|":
            if cur:
                parts.append(cur)
                cur = []
            continue
        cur.append(tok)
    if cur:
        parts.append(cur)
    return parts


def _extract_heredocs(tokens):
    """Удаляет тела heredoc (<<DELIM ... DELIM) — это данные, не команды."""
    out, i = [], 0
    while i < len(tokens):
        tok = tokens[i]
        out.append(tok)
        if tok in ("<<", "<<-") and i + 1 < len(tokens):
            delim = tokens[i + 1]
            out.append(delim)
            i += 2
            while i < len(tokens) and tokens[i] != delim:
                i += 1
            i += 1  # закрывающий разделитель — синтаксис, не аргумент
            continue
        i += 1
    return out


def _redirect_targets(tokens):
    """Цели записи через > >> &> >| <> (fd-префикс '2' — отдельный токен)."""
    targets = []
    i = 0
    while i < len(tokens):
        tok = tokens[i]
        if REDIRECT_RE.match(tok) and ">" in tok:
            # '>&2' / '<&0' — дублирование fd, файла нет
            if tok.endswith("&") and i + 1 < len(tokens) and tokens[i + 1].isdigit():
                i += 2
                continue
            if i + 1 < len(tokens):
                targets.append(tokens[i + 1])
                i += 2
                continue
        i += 1
    return targets


def _strip_prefix(tokens):
    """Снимает VAR=val, обёртки (sudo/env/...), ключевые слова и их опции."""
    while tokens:
        t = tokens[0]
        if ASSIGN_RE.match(t):
            tokens.pop(0)
            continue
        if t in WRAPPERS:
            wrapper = tokens.pop(0)
            while tokens and tokens[0].startswith("-"):
                opt = tokens.pop(0)
                if opt in OPT_WITH_VALUE and tokens:
                    tokens.pop(0)
            if wrapper in WRAPPER_EXTRA_ARG and tokens:
                tokens.pop(0)
            continue
        if t in KEYWORDS:
            tokens.pop(0)
            continue
        break
    return tokens


def _positionals(tokens):
    """Позиционные аргументы без флагов, '--' и значений опций."""
    args, skip_next = [], False
    for tok in tokens:
        if skip_next:
            skip_next = False
            continue
        if tok == "--":
            continue
        if tok in CMD_VALUE_OPTS:
            skip_next = True
            continue
        if tok.startswith("-"):
            continue
        args.append(tok)
    return args


def _option_values(tokens):
    """Значения вида --opt=/path и -o/path среди аргументов."""
    vals = []
    for tok in tokens:
        m = re.match(r"^--?[A-Za-z][\w-]*=(.+)$", tok)
        if m:
            vals.append(m.group(1))
    return vals


def _expand(target):
    return os.path.expandvars(os.path.expanduser(target))


def _is_outside(target, cwd):
    try:
        t = Path(_expand(target))
        if not t.is_absolute():
            t = cwd / t
        t = t.resolve()
        cwd = cwd.resolve()
        return t != cwd and cwd not in t.parents
    except Exception:
        return True


def _result(risk, reason):
    return {"risk": risk, "reason": reason}


def _target_dir(args, names=("-t", "--target-directory")):
    """Значение флага целевой директории (-t, -C, -d и т.п.)."""
    for i, a in enumerate(args):
        if a in names and i + 1 < len(args):
            return args[i + 1]
    return None


def _targets_for_write(base, args):
    """Определяет цели записи/удаления для известных команд."""
    pos = _positionals(args)
    tdir = _target_dir(args)
    extra = ([tdir] if tdir else []) + _option_values(args)
    if not pos and not extra:
        return []
    if base in ALL_ARGS_TARGETS or base in IN_PLACE:
        return pos + extra
    if base in LAST_ARG_TARGET:
        return ([pos[-1]] if pos else []) + extra
    if base == "dd":
        return [a.split("=", 1)[1] for a in args
                if a.startswith("of=")] + extra
    return pos + extra


def _find_exec_subcommands(args):
    """Вытаскивает команды из find -exec/-execdir/-ok/-okdir."""
    subs, i = [], 0
    while i < len(args):
        if args[i] in ("-exec", "-execdir", "-ok", "-okdir"):
            j = i + 1
            while j < len(args) and args[j] not in (";", "+"):
                j += 1
            if j > i + 1:
                subs.append(args[i + 1:j])
            i = j
        i += 1
    return subs


def _analyze_sed(args, cwd, raw_has_backtick):
    """sed: -i пишет в файлы-аргументы; w/W в скрипте пишут даже без -i."""
    has_i = any(a == "-i" or a.startswith("-i") or
                a.startswith("--in-place") for a in args)
    has_e = any(a == "-e" or a.startswith("--expression=") or
                (a.startswith("-e") and len(a) > 2) for a in args)
    pos = _positionals(args)
    files = pos if has_e else pos[1:]
    targets = list(files) if has_i else []
    script = " ".join(a for a in args if not a.startswith("-"))
    for m in re.finditer(r"(?:^|[;\n])\s*[wW]\s+(\S+)", script):
        targets.append(m.group(1))
    bad = [t for t in targets if _is_outside(t, cwd)]
    if bad:
        return _result("high",
                       f"опасно: sed пишет за пределами ({cwd}): {bad}")
    if targets:
        return _result("safe" if not raw_has_backtick else "medium",
                       f"sed пишет только внутри ({cwd}): {targets}")
    if re.search(r"(?:^|[;\n])\s*e(?:\s|$)", script):
        return _result("medium", "sed: команда e выполняет shell-команды")
    return _result("medium", "sed: неоднозначная команда")


def _analyze_segment(tokens, cwd, depth):
    """Анализирует один простую команду (без разделителей и пайпов)."""
    tokens = _extract_heredocs(tokens)
    redirect = _redirect_targets(tokens)
    tokens = [t for t in tokens
              if not (REDIRECT_RE.match(t) and ">" in t)]
    # убрать операции редиректа и их аргументы (цели и fd)
    cleaned, skip = [], False
    for i, t in enumerate(tokens):
        if skip:
            skip = False
            continue
        if REDIRECT_RE.match(t):
            if i + 1 < len(tokens) and not (
                    t.endswith("&") and tokens[i + 1].isdigit()):
                skip = True
            continue
        cleaned.append(t)
    tokens = _strip_prefix(cleaned)
    if not tokens:
        return None

    base = tokens[0]
    args = tokens[1:]

    # Редиректы пишут в файл при любой команде
    bad_redirect = [t for t in redirect if _is_outside(t, cwd)]
    if bad_redirect:
        return _result("high",
                       f"опасно: запись за пределы текущей директории ({cwd}) "
                       f"через перенаправление: {bad_redirect}")

    # Подстановка команд: $(...) уже разбита скобками, `...` — внутри токенов
    raw_has_backtick = any("`" in t for t in tokens)

    # Рекурсивный анализ вложенных команд
    if depth < 5:
        if base in SHELLS and "-c" in args:
            i = args.index("-c")
            if i + 1 < len(args):
                return _analyze_raw(args[i + 1], cwd, depth + 1)
        if base == "eval":
            return _analyze_raw(" ".join(args), cwd, depth + 1)
        if base in ("source", ".") and args:
            return _analyze_raw(" ".join(args[1:]), cwd, depth + 1)
        if base == "trap" and args:
            return _analyze_raw(args[0], cwd, depth + 1)

    if base in READ_ONLY and base != "find":
        risk = "medium" if raw_has_backtick else "safe"
        return _result(risk, "только чтение" +
                       (" (есть обратные кавычки — проверьте подстановку)"
                        if raw_has_backtick else ""))

    if base == "find":
        subs = _find_exec_subcommands(args)
        results = []
        for sub in subs:
            r = _analyze_segment(sub, cwd, depth + 1)
            if r:
                results.append(r)
        if any(a == "-delete" for a in args):
            paths = [t for t in args if not t.startswith("-")]
            bad = [t for t in paths if _is_outside(t, cwd)]
            if bad:
                results.append(_result(
                    "high", f"опасно: find -delete за пределами ({cwd}): {bad}"))
            else:
                results.append(_result(
                    "medium", "find -delete: удаление по результатам поиска"))
        if results:
            return max(results, key=lambda r: RISK_RANK[r["risk"]])
        if any(a.startswith("-fprint") or a == "-fls" for a in args):
            files = _positionals(args)
            bad = [t for t in files if _is_outside(t, cwd)]
            if bad:
                return _result("high", f"опасно: find пишет отчёт вне ({cwd}): {bad}")
        return _result("medium" if raw_has_backtick else "safe",
                       "find: чтение" +
                       (" (проверьте выражение)" if raw_has_backtick else ""))

    if base in CODE_EXEC:
        return _result("medium", f"выполняет вложенную команду: {base}")

    if base == "sed":
        return _analyze_sed(args, cwd, raw_has_backtick)

    if base in NET_TOOLS:
        targets = []
        for i, a in enumerate(args):
            if a in ("-o", "-O", "--output", "--output-document",
                     "--remote-name") and i + 1 < len(args):
                targets.append(args[i + 1])
        targets += _option_values(args)
        bad = [t for t in targets if _is_outside(t, cwd)]
        if bad:
            return _result("high",
                           f"опасно: {base} пишет за пределами ({cwd}): {bad}")
        return _result("medium", f"неоднозначная команда: {base}")

    if base in ARCHIVERS:
        td = _target_dir(args, ("-C", "-d", "--directory"))
        attached = [a[2:] for a in args
                    if a.startswith("-o") and len(a) > 2]
        targets = ([td] if td else []) + attached + _option_values(args)
        bad = [t for t in targets if _is_outside(t, cwd)]
        if bad:
            return _result("high",
                           f"опасно: {base} работает за пределами ({cwd}): {bad}")
        return _result("medium",
                       f"{base}: распаковка/упаковка архива (содержимое "
                       "архива не проверяется)")

    if base in WRITE_LIKE or base in IN_PLACE:
        op = "delete" if base in DELETE_OPS else "write"
        targets = _targets_for_write(base, args)
        if not targets:
            return _result("medium", f"{op}: цель не определена")
        bad = []
        unknown_var = False
        for t in targets:
            ex = _expand(t)
            if "$" in ex:
                unknown_var = True
            if _is_outside(t, cwd):
                bad.append(t)
        if bad:
            return _result(
                "high", f"опасно: {op} за пределами текущей директории "
                        f"({cwd}): {bad}")
        note = " (есть переменные в путях — проверьте)" if unknown_var else ""
        return _result("safe" if not raw_has_backtick else "medium",
                       f"{op} только внутри текущей директории ({cwd}): "
                       f"{targets}{note}")

    return _result("medium", f"неоднозначная команда: {base}")


def _analyze_raw(command, cwd, depth=0):
    """Анализирует команду целиком: токены -> statements -> pipelines."""
    try:
        tokens = _extract_heredocs(_tokenize(command))
    except ValueError as e:
        return _result("high", f"не удалось разобрать команду: {e}")
    if not tokens:
        return _result("unknown", "пустая команда")

    cwd = Path(cwd).resolve()
    stmt_worsts = []
    for stmt, in_subshell in _split_statements(tokens):
        # пайплайн: все элементы видят cwd на входе в statement
        stmt_cwd = cwd
        stmt_results = []
        for part in _split_pipeline(stmt):
            r = _analyze_segment(list(part), stmt_cwd, depth)
            if r:
                stmt_results.append(r)
        if stmt_results:
            stmt_worsts.append(
                max(stmt_results, key=lambda r: RISK_RANK[r["risk"]]))
        # cd меняет cwd только на верхнем уровне и вне пайплайна
        if not in_subshell and len(_split_pipeline(stmt)) == 1:
            toks = _strip_prefix(list(stmt))
            if toks and toks[0] == "cd":
                pos = _positionals(toks[1:])
                target = pos[-1] if pos else "~"
                try:
                    p = (cwd / _expand(target)).resolve()
                    if p.is_dir():
                        cwd = p
                except Exception:
                    pass
    if not stmt_worsts:
        return _result("unknown", "нет исполняемых команд")
    return max(stmt_worsts, key=lambda r: RISK_RANK[r["risk"]])


def analyze(command, cwd=None):
    return _analyze_raw(command, cwd or os.getcwd())


if __name__ == "__main__":
    if len(sys.argv) >= 3:
        cwd, command = sys.argv[1], " ".join(sys.argv[2:])
    else:
        print("Использование: check_cmd.py <cwd> <команда>")
        sys.exit(2)
    result = analyze(command, cwd)
    # stdout — машиночитаемый результат для сервера; человекочитаемый
    # отчёт дублируется в stderr для отладки.
    print(f"команда: {command}", file=sys.stderr)
    print(f"cwd: {cwd}", file=sys.stderr)
    print(f"уровень: {result['risk']}", file=sys.stderr)
    print(f"причина: {result['reason']}", file=sys.stderr)
    print(json.dumps({"risk": result["risk"], "reason": result["reason"]},
                     ensure_ascii=False))
