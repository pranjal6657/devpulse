# Backs up the database to backups\devpulse-DATE.sql. Run from the project folder.
param([string]$User = "devpulse", [string]$Db = "devpulse")
New-Item -ItemType Directory -Force backups | Out-Null
$file = "backups\devpulse-" + (Get-Date -Format "yyyyMMdd-HHmmss") + ".sql"
cmd /c "docker compose exec -T db pg_dump -U $User $Db > `"$file`""
if ($LASTEXITCODE -ne 0) { Write-Error "Backup failed. Is the stack running?"; exit 1 }
Write-Host "Saved $file"
