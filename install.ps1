# Instala la delegación de subagentes nan en la configuración global de OpenCode.
# Uso: powershell -ExecutionPolicy Bypass -File install.ps1
#Requires -Version 5.1
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path

$configRoot = Join-Path $HOME '.config\opencode'
if ($env:XDG_CONFIG_HOME) { $configRoot = Join-Path $env:XDG_CONFIG_HOME 'opencode' }

if (-not (Get-Command opencode -ErrorAction SilentlyContinue)) {
    Write-Host 'opencode no esta en el PATH. Instalalo primero: https://opencode.ai'
    exit 1
}

# 1. Los agentes —verificacion, revision, documentacion, interfaz, tablero y orquestador—
# y la herramienta del flujo, en el mismo directorio.
$agentsDir = Join-Path $configRoot 'agents'
New-Item -ItemType Directory -Force -Path $agentsDir | Out-Null
$stamp = Get-Date -Format yyyyMMddHHmmss
Get-ChildItem (Join-Path $here 'agents\*') -File | ForEach-Object {
    $target = Join-Path $agentsDir $_.Name
    if ((Test-Path $target) -and ((Get-FileHash $_.FullName).Hash -ne (Get-FileHash $target).Hash)) {
        Copy-Item $target ($target + '.bak.' + $stamp)
        Write-Host "Copia previa del agente: $target.bak.$stamp"
    }
    Copy-Item -Force $_.FullName $agentsDir
}
Write-Host "Agentes copiados en $agentsDir :"
Get-ChildItem $agentsDir -File | Where-Object { $_.Name -notlike '*.bak.*' } | ForEach-Object { Write-Host "  $($_.Name)" }

# 1a. El runner de orquestacion: binario estatico junto a los agentes.
# Origen, en orden: RUNNER_BIN (binario local ya compilado), el Release de la
# version de runner-go/VERSION (RUNNER_BIN_URL, o RUNNER_RELEASE_BASE_URL y
# RUNNER_ASSET) y, si la red falla, compilacion Go de desarrollo.
$runnerTarget = Join-Path $agentsDir 'orchestrator-runner.exe'
$runnerVersion = (Get-Content (Join-Path $here 'runner-go\VERSION') -Raw).Trim()
$runnerAsset = if ($env:RUNNER_ASSET) { $env:RUNNER_ASSET } else { 'orchestrator-runner-windows-amd64.exe' }
$runnerBase = if ($env:RUNNER_RELEASE_BASE_URL) { $env:RUNNER_RELEASE_BASE_URL } else { "https://github.com/fred66sp/nan-opencode-delegation/releases/download/v$runnerVersion" }
$runnerUrl = if ($env:RUNNER_BIN_URL) { $env:RUNNER_BIN_URL } else { "$runnerBase/$runnerAsset" }
$runnerTmp = Join-Path ([System.IO.Path]::GetTempPath()) ('orchestrator-runner-' + [guid]::NewGuid().ToString('N') + '.exe')
$runnerReady = $false
if ($env:RUNNER_BIN) {
    if (-not (Test-Path $env:RUNNER_BIN)) {
        Write-Host "error: RUNNER_BIN no existe: $env:RUNNER_BIN"
        exit 1
    }
    Copy-Item $env:RUNNER_BIN $runnerTmp
    $runnerReady = $true
}
else {
    try {
        Invoke-WebRequest -Uri $runnerUrl -OutFile $runnerTmp -UseBasicParsing -TimeoutSec 60
        $runnerReady = $true
    }
    catch {
        Write-Host "Sin Release descargable en $runnerUrl"
    }
}
if (-not $runnerReady -and (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Host 'Compilo con go build.'
    Push-Location (Join-Path $here 'runner-go')
    try {
        & go build -buildvcs=false -ldflags "-X main.version=$runnerVersion" -o $runnerTmp ./cmd/orchestrator-runner
        $runnerReady = ($LASTEXITCODE -eq 0)
    }
    finally {
        Pop-Location
    }
}
if (-not $runnerReady) {
    if (Test-Path $runnerTmp) { Remove-Item $runnerTmp -Force }
    Write-Host 'error: no pude obtener el binario orchestrator-runner.'
    Write-Host "  Sin Release descargable en $runnerUrl y sin go en el PATH. Dos salidas:"
    Write-Host "  1) descarga $runnerAsset del Release v$runnerVersion y ejecuta con RUNNER_BIN=<ruta> .\install.ps1"
    Write-Host '  2) instala Go y compilalo: cd runner-go; go build -buildvcs=false -o orchestrator-runner.exe .\cmd\orchestrator-runner'
    exit 1
}
if ((Test-Path $runnerTarget) -and ((Get-FileHash $runnerTmp).Hash -ne (Get-FileHash $runnerTarget).Hash)) {
    Copy-Item $runnerTarget ($runnerTarget + '.bak.' + $stamp)
    Write-Host "Copia previa del runner: $runnerTarget.bak.$stamp"
}
Copy-Item -Force $runnerTmp $runnerTarget
Remove-Item $runnerTmp -Force
Write-Host "Runner instalado en $runnerTarget (version $runnerVersion)"

# 1b. Retirada del runner Python: la transicion Go cerro con equivalencia probada y
# el paquete ya no lo distribuye. Copia .bak siempre antes de borrar, como en
# tasks-agent; el rollback sigue en el arnes de equivalencia y las copias previas.
$legacyRunner = Join-Path $agentsDir 'orchestrator-runner.py'
if (Test-Path $legacyRunner) {
    Copy-Item $legacyRunner ($legacyRunner + '.bak.' + $stamp)
    Write-Host "Copia previa de orchestrator-runner.py: $legacyRunner.bak.$stamp"
    Remove-Item $legacyRunner
    Write-Host "orchestrator-runner.py retirado de $agentsDir (el binario Go esta en uso)"
}

# 1c. El comando `runner` en el PATH del usuario, equivalente a `acm` en ~/.local/bin:
# una copia del binario instalado en $HOME\.local\bin y una entrada en el PATH de
# usuario (sin symlink, que en Windows exige modo desarrollador o admin). Idempotente
# y reversible (borrar la copia y la entrada del PATH basta); si el nombre lo ocupa
# un fichero ajeno, se avisa y no se sobrescribe.
$binDir = Join-Path $HOME '.local\bin'
New-Item -ItemType Directory -Force -Path $binDir | Out-Null
$runnerCmd = Join-Path $binDir 'runner.exe'
if (Test-Path $runnerCmd) {
    if ((Get-FileHash $runnerTarget).Hash -ne (Get-FileHash $runnerCmd).Hash) {
        Copy-Item $runnerCmd ($runnerCmd + '.bak.' + $stamp)
        Write-Host "Copia previa del comando runner: $runnerCmd.bak.$stamp"
        Copy-Item -Force $runnerTarget $runnerCmd
        Write-Host "Comando runner actualizado en $runnerCmd"
    }
    else { Write-Host "Comando runner ya disponible en $runnerCmd" }
}
else {
    Copy-Item $runnerTarget $runnerCmd
    Write-Host "Comando runner instalado en $runnerCmd"
}
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if ($userPath -split ';' -notcontains $binDir) {
    [Environment]::SetEnvironmentVariable('Path', (($userPath -as [string]).TrimEnd(';') + ';' + $binDir), 'User')
    Write-Host "Anadido $binDir al PATH de usuario (aplica en sesiones nuevas)"
}

# 1d. El registro auxiliar de fricciones: binario junto a los agentes y copia del
# comando `frictions` en $HOME\.local\bin, con la misma regla que `runner`: la
# segunda pasada no toca nada y una copia distinta se guarda como .bak antes de
# actualizarla. Es auxiliar: sin FRICTIONS_BIN ni go se avisa y la instalacion sigue.
$frictionsTarget = Join-Path $agentsDir 'orchestrator-frictions.exe'
$frictionsTmp = Join-Path ([System.IO.Path]::GetTempPath()) ('orchestrator-frictions-' + [guid]::NewGuid().ToString('N') + '.exe')
$frictionsReady = $false
if ($env:FRICTIONS_BIN) {
    if (Test-Path $env:FRICTIONS_BIN) {
        Copy-Item $env:FRICTIONS_BIN $frictionsTmp
        $frictionsReady = $true
    }
    else { Write-Host "aviso: FRICTIONS_BIN no existe: $env:FRICTIONS_BIN; se intenta compilar" }
}
if (-not $frictionsReady -and (Get-Command go -ErrorAction SilentlyContinue)) {
    Push-Location (Join-Path $here 'runner-go')
    try {
        & go build -buildvcs=false -o $frictionsTmp ./cmd/frictions
        $frictionsReady = ($LASTEXITCODE -eq 0)
    }
    finally {
        Pop-Location
    }
}
if (-not $frictionsReady) {
    if (Test-Path $frictionsTmp) { Remove-Item $frictionsTmp -Force }
    Write-Host "aviso: no pude obtener el binario orchestrator-frictions (sin FRICTIONS_BIN ni go); el registro de fricciones queda sin instalar."
}
else {
    if ((Test-Path $frictionsTarget) -and ((Get-FileHash $frictionsTmp).Hash -ne (Get-FileHash $frictionsTarget).Hash)) {
        Copy-Item $frictionsTarget ($frictionsTarget + '.bak.' + $stamp)
        Write-Host "Copia previa de frictions: $frictionsTarget.bak.$stamp"
    }
    Copy-Item -Force $frictionsTmp $frictionsTarget
    Remove-Item $frictionsTmp -Force
    Write-Host "Registro de fricciones instalado en $frictionsTarget"
    $frictionsCmd = Join-Path $binDir 'frictions.exe'
    if (Test-Path $frictionsCmd) {
        if ((Get-FileHash $frictionsTarget).Hash -eq (Get-FileHash $frictionsCmd).Hash) {
            Write-Host "Comando frictions ya disponible en $frictionsCmd"
        }
        else {
            Copy-Item $frictionsCmd ($frictionsCmd + '.bak.' + $stamp)
            Copy-Item -Force $frictionsTarget $frictionsCmd
            Write-Host "Comando frictions actualizado en $frictionsCmd"
        }
    }
    else {
        Copy-Item $frictionsTarget $frictionsCmd
        Write-Host "Comando frictions instalado en $frictionsCmd"
    }
}

# 1e. Retirada de tasks-agent: AIF cubre sus operaciones y el tablero va directo.
# Copia .bak siempre antes de borrar: el paquete ya no distribuye el fichero y una
# version personalizada se conservaria solo con la copia. La segunda pasada no
# crea otra porque el fichero ya no existe.
$legacyAgent = Join-Path $agentsDir 'tasks-agent.md'
if (Test-Path $legacyAgent) {
    Copy-Item $legacyAgent ($legacyAgent + '.bak.' + $stamp)
    Write-Host "Copia previa de tasks-agent.md: $legacyAgent.bak.$stamp"
    Remove-Item $legacyAgent
    Write-Host "tasks-agent.md retirado de $agentsDir (el tablero va directo por AIF)"
}

# 2. Los comandos nativos, en commands/ del mismo directorio de configuracion.
$commandsDir = Join-Path $configRoot 'commands'
New-Item -ItemType Directory -Force -Path $commandsDir | Out-Null
Get-ChildItem (Join-Path $here 'commands\*') -File | ForEach-Object {
    $target = Join-Path $commandsDir $_.Name
    if ((Test-Path $target) -and ((Get-FileHash $_.FullName).Hash -ne (Get-FileHash $target).Hash)) {
        Copy-Item $target ($target + '.bak.' + $stamp)
        Write-Host "Copia previa del comando: $target.bak.$stamp"
    }
    Copy-Item -Force $_.FullName $commandsDir
}
Write-Host "Comandos copiados en $commandsDir :"
Get-ChildItem $commandsDir -File | Where-Object { $_.Name -notlike '*.bak.*' } | ForEach-Object { Write-Host "  $($_.Name)" }

# 3. El plugin de servidor que inyecta la fase del orquestador en el system prompt.
# Vive en plugins/ y no se registra en cli.json: lo carga el servidor, no la TUI.
$serverPluginSrc = Join-Path $here 'plugins\orchestrator-phase.ts'
if (-not (Test-Path $serverPluginSrc)) {
    Write-Host "error: no existe $serverPluginSrc : el paquete esta incompleto"
    exit 1
}
$serverPluginDir = Join-Path $configRoot 'plugins'
New-Item -ItemType Directory -Force -Path $serverPluginDir | Out-Null
$serverPluginTarget = Join-Path $serverPluginDir 'orchestrator-phase.ts'
if ((Test-Path $serverPluginTarget) -and ((Get-FileHash $serverPluginSrc).Hash -ne (Get-FileHash $serverPluginTarget).Hash)) {
    Copy-Item $serverPluginTarget ($serverPluginTarget + '.bak.' + $stamp)
    Write-Host "Copia previa del plugin de servidor: $serverPluginTarget.bak.$stamp"
}
Copy-Item -Force $serverPluginSrc $serverPluginTarget
Write-Host "Plugin de servidor copiado en $serverPluginTarget"

# 4. El plugin TUI del estado de orquestacion, con sus fuentes. Sin node_modules:
# OpenCode resuelve sus dependencias en runtime. Va en cli-plugins y se registra en
# cli.json: un paquete solo-TUI no puede vivir en plugins/ (el servidor lo cargaria
# y colisiona con su OpenTUI interno) y solo la TUI debe importarlo.
$pluginSrc = Join-Path $here 'plugins\orchestrator-status'
$pluginDir = Join-Path $configRoot 'cli-plugins\orchestrator-status'
Get-ChildItem $pluginSrc -Recurse -File | Where-Object { $_.FullName -notmatch '\\node_modules\\' } | ForEach-Object {
    $rel = $_.FullName.Substring($pluginSrc.Length).TrimStart('\')
    $target = Join-Path $pluginDir $rel
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $target) | Out-Null
    if ((Test-Path $target) -and ((Get-FileHash $_.FullName).Hash -ne (Get-FileHash $target).Hash)) {
        Copy-Item $target ($target + '.bak.' + $stamp)
        Write-Host "Copia previa del plugin: $target.bak.$stamp"
    }
    Copy-Item -Force $_.FullName $target
}
Write-Host "Plugin copiado en $pluginDir :"
Get-ChildItem $pluginDir -Recurse -File | Where-Object { $_.Name -notlike '*.bak.*' } | ForEach-Object { Write-Host "  $($_.Name)" }

$cliJson = Join-Path $configRoot 'cli.json'
$cliBak = Join-Path $configRoot ("cli.json.bak." + $stamp)
if (Test-Path $cliJson) { Copy-Item $cliJson $cliBak }
try {
    if (Test-Path $cliJson) { $cli = Get-Content $cliJson -Raw | ConvertFrom-Json } else { $cli = $null }
    if ($null -eq $cli) { $cli = [pscustomobject]@{} }
    if ($null -eq $cli.PSObject.Properties['plugins'] -or $null -eq $cli.plugins) {
        $cli | Add-Member -MemberType NoteProperty -Name 'plugins' -Value @()
    }
    if ($cli.plugins -isnot [array] -and $cli.plugins) {
        throw "la clave 'plugins' no es una lista"
    }
    $pluginsList = @($cli.plugins)
    if ($pluginsList -notcontains $pluginDir) {
        $cli.plugins = $pluginsList + $pluginDir
    }
    $cli | ConvertTo-Json -Depth 20 | Set-Content -Path $cliJson -Encoding UTF8
    Write-Host "Plugin registrado en cli.json (copia previa en $cliBak, si existia)"
} catch {
    if (Test-Path $cliBak) { Copy-Item $cliBak $cliJson -Force }
    Write-Host "No pude actualizar $cliJson automaticamente: $($_.Exception.Message)"
    Write-Host "Anade a mano la ruta del plugin a la clave plugins de cli.json:"
    Write-Host "  \"plugins\": [ \"$pluginDir\", ... ]"
}

# 5. Modelos de explore y general. La regla global que deniega tasks_* vive en
# configuraciones anteriores; se retira cuando coincide exactamente con la entrada
# conocida y no hay mas reglas de ese tipo, sin tocar nada ajeno.
$dest = @('opencode.jsonc', 'opencode.json') |
    ForEach-Object { Join-Path $configRoot $_ } |
    Where-Object { Test-Path $_ } |
    Select-Object -First 1

if (-not $dest) {
    $dest = Join-Path $configRoot 'opencode.jsonc'
    Copy-Item (Join-Path $here 'config\opencode.jsonc') $dest
    Write-Host "Configuracion creada: $dest"
}
else {
    $backup = "$dest.bak.$(Get-Date -Format yyyyMMddHHmmss)"
    Copy-Item $dest $backup
    try {
        $data = Get-Content $dest -Raw | ConvertFrom-Json
        $agentsProp = $data.PSObject.Properties['agents']
        if (-not $agentsProp -or $null -eq $agentsProp.Value) {
            if ($agentsProp) { $data.PSObject.Properties.Remove('agents') }
            $data | Add-Member -NotePropertyName agents -NotePropertyValue ([pscustomobject]@{})
        }
        elseif (-not ($agentsProp.Value -is [pscustomobject])) {
            throw "la clave 'agents' no es un objeto"
        }
        $agents = $data.agents
        $oldProp = $data.PSObject.Properties['agent']
        if ($oldProp -and ($oldProp.Value -is [pscustomobject])) {
            foreach ($name in @('explore', 'general')) {
                $entry = $oldProp.Value.PSObject.Properties[$name]
                if ($entry) {
                    if ($agents.PSObject.Properties[$name]) { $agents.($name) = $entry.Value }
                    else { $agents | Add-Member -NotePropertyName $name -NotePropertyValue $entry.Value }
                    $oldProp.Value.PSObject.Properties.Remove($name)
                }
            }
            if (@($oldProp.Value.PSObject.Properties).Count -eq 0) {
                $data.PSObject.Properties.Remove('agent')
            }
            else {
                Write-Host "Aviso: la configuracion conserva la clave obsoleta 'agent' con otras entradas; los overrides de explore y general se han movido a 'agents'."
            }
        }
        elseif ($oldProp) {
            Write-Host "Aviso: la clave obsoleta 'agent' no es un objeto; no se migra."
        }
        foreach ($pair in @(
            @{ Name = 'explore'; Model = [pscustomobject]@{ providerID = 'opencode-go'; model = 'hy4-flash'; variant = 'none' } },
            @{ Name = 'general'; Model = [pscustomobject]@{ providerID = 'opencode-go'; model = 'deepseek-v4.1-flash'; variant = 'high' } }
        )) {
            $entry = [pscustomobject]@{ model = $pair.Model; permissions = @([pscustomobject]@{ action = 'skill'; resource = '*'; effect = 'deny' }) }
            if ($agents.PSObject.Properties[$pair.Name]) { $agents.($pair.Name) = $entry }
            else { $agents | Add-Member -NotePropertyName $pair.Name -NotePropertyValue $entry }
        }
        $permsProp = $data.PSObject.Properties['permissions']
        if ($permsProp -and $permsProp.Value -is [array]) {
            $rules = @($permsProp.Value)
            $legacy = $rules | Where-Object { $_ -is [pscustomobject] -and $_.action -eq 'tasks_*' -and $_.resource -eq '*' -and $_.effect -eq 'deny' }
            $near = $rules | Where-Object { $_ -is [pscustomobject] -and $_.action -eq 'tasks_*' -and ($_.resource -ne '*' -or $_.effect -ne 'deny') }
            if ($near -and -not $legacy) {
                Write-Host "Aviso: hay una regla de tasks_* que no coincide con la entrada conocida; se conserva sin tocarla."
            }
            if ($legacy) {
                $rest = @($rules | Where-Object { -not ($_ -is [pscustomobject] -and $_.action -eq 'tasks_*' -and $_.resource -eq '*' -and $_.effect -eq 'deny') })
                if ($rest.Count -gt 0) { $data.permissions = $rest } else { $data.PSObject.Properties.Remove('permissions') }
                Write-Host "Retirada la regla global de tasks_* (la herramienta ya no existe en Tasks-AI v0.2.0)."
            }
        }
        elseif ($permsProp -and ($permsProp.Value -is [pscustomobject])) {
            # ConvertFrom-Json desenrolla el array de un solo elemento: una única regla llega como objeto.
            $rule = $permsProp.Value
            if ($rule.action -eq 'tasks_*' -and $rule.resource -eq '*' -and $rule.effect -eq 'deny') {
                $data.PSObject.Properties.Remove('permissions')
                Write-Host "Retirada la regla global de tasks_* (la herramienta ya no existe en Tasks-AI v0.2.0)."
            }
            elseif ($rule.action -eq 'tasks_*') {
                Write-Host "Aviso: hay una regla de tasks_* que no coincide con la entrada conocida; se conserva sin tocarla."
            }
            else {
                Write-Host "Aviso: la clave 'permissions' no es una lista; la regla de tasks_* se conserva sin tocarla."
            }
        }
        $utf8 = New-Object System.Text.UTF8Encoding($false)
        [System.IO.File]::WriteAllText($dest, (ConvertTo-Json $data -Depth 100), $utf8)
        Write-Host "Configuracion actualizada: $dest (copia previa en $backup)"
    }
    catch {
        Write-Host "No pude actualizar $dest automaticamente: el fichero tiene comentarios JSONC o la clave 'agents' no es un objeto."
        Write-Host "Copia previa en $backup. Anade a mano este bloque dentro del objeto raiz:"
        Write-Host ''
        Write-Host '  "agents": {'
        Write-Host '    "explore": { "model": { "providerID": "opencode-go", "model": "hy4-flash", "variant": "none" }, "permissions": [ { "action": "skill", "resource": "*", "effect": "deny" } ] },'
        Write-Host '    "general": { "model": { "providerID": "opencode-go", "model": "deepseek-v4.1-flash", "variant": "high" }, "permissions": [ { "action": "skill", "resource": "*", "effect": "deny" } ] }'
        Write-Host '  }'
    }
}

Write-Host ''
Write-Host 'Siguiente paso, si los proveedores SubQ o DeepSeek no estan autenticados en esta maquina:'
Write-Host '  opencode auth login        # elige el proveedor (SubQ o DeepSeek) y pega su API key'
Write-Host ''
Write-Host 'Comprobacion:'
Write-Host "  opencode models | Select-String 'opencode-go/'"
Write-Host "  opencode api get /api/agent | Select-String 'orchestrator|verify|review|docs|ui'"
