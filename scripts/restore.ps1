# Restores a backup: .\scripts\restore.ps1 backups\devpulse-20260101-120000.sql
param([Parameter(Mandatory=$true)][string]$File, [string]$User = "devpulse", [string]$Db = "devpulse")
if (-not (Test-Path $File)) { Write-Error "File not found: $File"; exit 1 }
cmd /c "docker compose exec -T db psql -U $User $Db < `"$File`""
