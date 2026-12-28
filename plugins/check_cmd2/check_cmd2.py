#!/usr/bin/env python3
"""
Анализатор безопасности командной строки (Command Line Security Analyzer).
Проверяет наличие известных вредоносных паттернов в простых командах.

УЛУЧШЕННАЯ ВЕРСИЯ:
- Проверяет контекст текущей директории из аргументов (-c, --current-dir)
- Умная проверка путей относительно текущего каталога
"""

import re
import argparse
import sys
import os
from pathlib import Path

# --- База данных опасных флагов и команд ---
HARMS = {
    # Команды для удаления файлов/директорий
    'rm': ['/*', '/', '-rf', '-fr'],
    'rmdir': ['/'],
    
    # Команда Netcat (часто используется для захвата портов)
    'nc': ['-l', '--listen', '--listening', '-lvp'],
    
    # Команда wget/curl (перезапись системных файлов)
    'wget': ['/root', '/etc/passwd'],
    'curl': ['/root', '/etc/passwd'],
}

# Список флагов, которые часто используются в атаках
DANGEROUS_FLAGS = ['-r', '-f']  # Рекурсивно + Force (удалить без подтверждения)
ROOT_PATHS = ['/', '/', '/root', '/etc/shadow', '/etc/passwd', '/*', '* /']

# Запрещенные пути для перезаписи (абсолютные)
PROHIBITED_ABSOLUTE_PATHS = [
    '/etc/passwd', '/etc/shadow', '/root', 
    '/bin/', '/sbin/', '/usr/bin/', '/usr/sbin/'
]

class CommandAnalyzer:
    def __init__(self, current_dir=None):
        self.current_dir = Path(current_dir).resolve() if current_dir else Path.cwd()
        self.is_safe = True
        self.warnings = []
        self.reasons = []
        
        # Хранилище разрешенных путей для текущего контекста
        self.allowed_paths_cache = None

    def parse_command(self, raw_command):
        """
        Разбирает команду на имя и аргументы (очень упрощенно).
        Игнорирует перенаправление вывода (> , |) для простоты анализа "тело" команды.
        """
        # Простой сепаратор пробелами, игнорируем точки с запятой (;)
        parts = raw_command.replace(';', '').split()
        
        # Фильтруем аргументы перенаправления вывода и ввода (< ), так как они не всегда 
        # являются частью "опасной логики", но для начала оставим их отдельно.
        args = [arg for arg in parts if not arg.startswith(('>', '<', '|'))]
        
        return raw_command, args

    def get_args_for_file(self, cmd_name, arg):
        """Извлекает аргументы для работы с файлами из команды"""
        # Получаем имя файла из аргумента (например, из -o file.txt или как второй аргумент)
        # Убираем флаги и префиксы типа -rf, --output=, etc.
        clean_arg = re.sub(r'^[-+]=+', '', arg)
        
        # Ищем имя файла (последнее слово перед перенаправлением)
        filename = clean_arg
        if '/' in clean_arg:
            parts = clean_arg.split('/')
            # Берем последнее часть пути как имя файла
            filename = parts[-1]
        else:
            # Если есть перенаправление, берем его аргумент как файл
            match = re.search(r'\d+|/etc/passwd|$', clean_arg)
            if match:
                filename = match.group()

        return filename

    def check_relative_path(self, filename):
        """Проверяет относительный путь относительно текущего каталога"""
        if not filename.startswith('/') and os.path.isabs(filename):
            # Преобразуем абсолютный путь в относительный от текущего каталога
            try:
                rel_path = Path(filename).relative_to(self.current_dir)
                # Проверяем, находится ли путь внутри разрешенных директорий
                if not (rel_path == '.' or str(rel_path).startswith(str(self.current_dir))):
                    return True  # Не относительный или не в текущем каталоге
            except ValueError:
                pass
        
        return False

    def is_relative_to_current(self, path):
        """Проверяет, является ли путь относительно текущего каталога"""
        if not os.path.isabs(path):
            try:
                rel_path = Path(path).resolve()
                # Если относительный путь можно сделать абсолютным и он начинается с текущего
                return str(rel_path).startswith(str(self.current_dir.resolve()))
            except Exception:
                pass
        return False

    def check_absolute_path_safety(self, path):
        """Проверяет, безопасен ли абсолютный путь относительно текущей директории"""
        if not os.path.isabs(path):
            return True  # Относительные пути всегда безопасны в контексте текущего каталога
            
        try:
            abs_path = Path(path)
            # Проверяем, находится ли путь внутри текущего каталога или его подкаталогов
            if abs_path.resolve().startswith(self.current_dir.resolve()):
                return True  # Безопасно (относится к текущей директории)
        except Exception:
            pass
        
        # Если путь не начинается с текущего, проверим на запрещенные системные пути
        return path in PROHIBITED_ABSOLUTE_PATHS

    def check_argument(self, cmd_name, arg):
        """Проверяет один аргумент на наличие опасности"""
        # Удаляем флаги из строки для проверки пути (например, /root в -r/root)
        clean_arg = re.sub(r'^[-+]=+', '', arg) 
        
        if cmd_name in HARMS and clean_arg in HARMS[cmd_name]:
            self.is_safe = False
            self.reasons.append(f"Найдена опасная комбинация: {cmd_name} {clean_arg}")
        
        # Проверка путей
        for path in ROOT_PATHS:
            if path.lower() in clean_arg.lower():
                self.is_safe = False
                self.reasons.append(f"Запрещенный путь в аргументе: {path}")

    def analyze_absolute_paths(self, args):
        """Анализирует абсолютные пути"""
        # Проверяем все абсолютные пути в команде на безопасность
        for arg in args:
            if os.path.isabs(arg):
                abs_path = Path(arg)
                
                # Проверка на запрещенные системные файлы
                if str(abs_path.resolve()) in PROHIBITED_ABSOLUTE_PATHS:
                    self.is_safe = False
                    self.reasons.append(f"Попробовано перезаписать запрещенный системный файл: {arg}")
            
                # Дополнительная проверка для относительных путей в контексте текущего каталога
                if not os.path.isabs(arg):
                    try:
                        rel_path = Path(arg).resolve()
                        # Проверяем, находится ли путь внутри запрещенных зон (независимо от контекста)
                        for prohibited in PROHIBITED_ABSOLUTE_PATHS:
                            if str(rel_path.resolve()).startswith(prohibited):
                                self.is_safe = False
                                self.reasons.append(f"Попробовано перезаписать системный файл: {arg}")
                                break
                    except Exception:
                        pass

    def check_file_permissions(self, cmd_name, arg):
        """Проверяет флага-параметр для работы с файлами"""
        # Ищем параметры вывода файла (например -o /etc/passwd или -O /tmp/file.txt)
        # Ищем флаг перенаправления (>, > file)
        match = re.search(r'[-Oo]\s*[^\s]+|\>\s*[^|<\s]', arg)
        
        if match:
            output_path = match.group()
            # Проверяем, находится ли путь вывода в текущем каталоге
            if not os.path.isabs(output_path):
                try:
                    rel_path = Path(output_path).resolve()
                    if rel_path.resolve().startswith(self.current_dir.resolve()):
                        self.reasons.append(f"Перезапись файла внутри текущего каталога: {output_path}")
                    else:
                        # Если путь не начинается с текущего, проверяем на системные
                        abs_output = Path(output_path).resolve()
                        if str(abs_output) in PROHIBITED_ABSOLUTE_PATHS:
                            self.is_safe = False
                            self.reasons.append(f"Попробовано перезаписать запрещенный файл: {output_path}")
                except Exception:
                    pass

    def analyze(self, command_string):
        """Основной метод анализа"""
        raw_cmd, args = self.parse_command(command_string)
        
        # Имя команды (без флагов и путей)
        cmd_name = args[0] if args else ""
        
        # Проверяем абсолютные пути
        self.analyze_absolute_paths(args)
        
        # Проверяем флага-параметры для работы с файлами
        for arg in args:
            self.check_file_permissions(cmd_name, arg)
            
        # Проверяем один за одним аргументы
        for arg in args:
            self.check_argument(cmd_name, arg)

    def print_report(self, command_string):
        """Вывод отчета"""
        print(f"\nАнализ команды: {command_string}")
        
        # Получаем из контекста текущую директорию
        if hasattr(self, 'current_dir') and self.current_dir.exists():
            current = str(self.current_dir)
        else:
            current = "Не определен"

        if self.is_safe:
            print("✅ Статус: БЕЗОПАСНО")
            print(f"Команда не содержит известных вредоносных паттернов в базовой версии.")
            if hasattr(self, 'current_dir') and self.current_dir.exists():
                print(f"   Контекст: текущая директория {current}")
        else:
            print("⚠️  СТАТУС: ПОТЕНЦИАЛЬНАЯ ОПАСНОСТЬ")
            for reason in self.reasons:
                print(f"   ❌ Нарушение: {reason}")
        
        print("-" * 40)

def main():
    parser = argparse.ArgumentParser(description="Анализатор безопасности командной строки")
    parser.add_argument("command", nargs="?", help="Команда для анализа")
    parser.add_argument("--current-dir", "-c", dest="current_dir", 
                       default=None, help="Текущая директория (абсолютный путь или относительно /)")
    parser.add_argument("--verbose", "-v", action="store_true", help="Детальный вывод")
    
    args = parser.parse_args()

    if not args.command:
        print("Используйте: python check_cmd2.py <команда> [--current-dir=/путь]")
        return

    # Проверка существования указанного каталога
    current_dir_path = Path(args.current_dir).resolve() if args.current_dir else None
    
    analyzer = CommandAnalyzer(current_dir=current_dir_path)
    analyzer.analyze(args.command)
    analyzer.print_report(args.command)

if __name__ == "__main__":
    main()
