#!/usr/bin/env python3
"""Эвристический анализатор команд.

Проверяет, не выходит ли операция записи/удаления за пределы
текущей директории. Это предпроверка, НЕ гарантия безопасности:
команду нельзя считать безопасной только по результату анализа.
"""
import os
import sys
import shlex
from pathlib import Path

DELETE_OPS = {"rm", "rmdir", "dd"}
WRITE_OPS = {"mv", "cp", "tee", "mkdir", "touch", "chmod", "chown", "ln", "sed", "truncate"}
WRITE_LIKE = DELETE_OPS | WRITE_OPS

def _strip_wrappers(tokens):
    while tokens and tokens[0] in {"sudo", "env", "time", "nice"}:
        if len(tokens) < 2:
            break
        tokens = tokens[1:]
    return tokens

def _extract_targets(tokens):
    base = tokens[0]
    args = tokens[1:]
    targets = []
    # перенаправления (после базовой команды)
    for i, tok in enumerate(args):
        if tok in (">", ">>", "2>", "2>>") and i + 1 < len(args):
            targets.append(args[i + 1])
    if targets:
        return targets, "redirect"
    # обычные пути среди аргументов
    for tok in args:
        if tok.startswith("-"):
            continue
        if "/" in tok or tok in (".", "..") or tok.startswith("."):
            targets.append(tok)
        elif "=" not in tok and ";" not in tok and "|" not in tok:
            targets.append(tok)
    # деструктивные команды: искать абсолютный путь в любом аргументе
    if base in DELETE_OPS and not targets:
        for tok in args:
            if tok.startswith("/"):
                targets.append(tok)
                break
    return targets, "args"

def _is_outside(target, cwd):
    try:
        t = Path(target)
        if not t.is_absolute():
            t = cwd / t
        t = t.resolve()
        cwd = cwd.resolve()
        return t != cwd and cwd not in t.parents
    except Exception:
        return True

def analyze(command, cwd=None):
    cwd = Path(cwd or os.getcwd()).resolve()
    try:
        tokens = shlex.split(command)
    except ValueError as e:
        return {"risk": "high", "reason": f"не удалось разобрать команду: {e}"}

    if not tokens:
        return {"risk": "unknown", "reason": "пустая команда"}

    tokens = _strip_wrappers(tokens)
    base = tokens[0] if tokens else ""

    if base in {"ls", "cat", "head", "tail", "grep", "find", "which", "echo",
               "pwd", "whoami", "df", "du", "ps", "top"}:
        return {"risk": "safe", "reason": "только чтение"}

    targets, how = _extract_targets(tokens)
    if base in DELETE_OPS:
        op = "delete"
    elif base in WRITE_OPS:
        op = "write"
    else:
        # неоднозначная команда — требует подтверждения
        return {"risk": "medium", "reason": f"неоднозначная команда: {base}"}

    if not targets:
        return {"risk": "medium", "reason": f"{op}: цель не определена ({how})"}

    outside = [t for t in targets if _is_outside(t, cwd)]
    if outside:
        return {
            "risk": "high",
            "reason": f"опасно: {op} за пределами текущей директории ({cwd}): {outside}",
        }
    return {
        "risk": "safe",
        "reason": f"{op} только внутри текущей директории ({cwd}): {targets}",
    }

if __name__ == "__main__":
    if len(sys.argv) >= 3:
        command, cwd = sys.argv[1], sys.argv[2]
    else:
        command = " ".join(sys.argv[1:]) or "ls -la"
        cwd = os.getcwd()
    result = analyze(command, cwd)
    print(f"команда: {command}")
    print(f"cwd: {cwd}")
    print(f"уровень: {result['risk']}")
    print(f"причина: {result['reason']}")
