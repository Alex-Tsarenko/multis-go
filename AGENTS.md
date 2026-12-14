# Правила проекта

Следуй правилам из pdtech/AGENTS.md

При изменении сабмодуля выполняй по требованию push, следующие инструкции:
cd <путь/к/подмодулю>
git checkout main
git add .
git commit -m <Описание изменений в submodule, без agent подписи>
git push origin main
cd ..
git add <путь/к/подмодулю>
git commit -m "update <имя субмодуля> submodule"
git push