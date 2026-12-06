param(
    [Parameter(Mandatory = $true, Position = 0)]
    [string]$FilePath
)

$package = Get-AppxPackage -Name KindlePreviewerApp -ErrorAction SilentlyContinue |
    Select-Object -First 1

if (-not $package -or -not $package.InstallLocation) {
    Write-Error 'Kindle Previewer is not installed for the current user.'
    exit 1
}

$exe = Join-Path $package.InstallLocation 'KindlePreviewerApp\KindlePreviewerApp.exe'

if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
    Write-Error "Kindle Previewer executable not found: $exe"
    exit 1
}

if (-not (Test-Path -LiteralPath $FilePath -PathType Leaf)) {
    Write-Error "File not found: $FilePath"
    exit 1
}

$resolvedPath = (Resolve-Path -LiteralPath $FilePath).ProviderPath
$extension = [System.IO.Path]::GetExtension($resolvedPath)
$hasEnvelope = $false

if ($extension -ieq '.kfx' -or $extension -ieq '.azw8') {
    try {
        $reader = [System.IO.BinaryReader]::new([System.IO.File]::OpenRead($resolvedPath))
        try {
            # Outer envelope signature: EA, "DRMION", EE.
            $hasEnvelope = [System.BitConverter]::ToString($reader.ReadBytes(8)) -ceq 'EA-44-52-4D-49-4F-4E-EE'
        }
        finally {
            $reader.Dispose()
        }
    }
    catch {
        Write-Error "Unable to read book header: $_"
        exit 1
    }
}

# Previewer 4.0.6 sends lowercase .azw8 to a reader that rejects envelopes.
# The exact mixed-case .Azw8 extension selects the reader that supports them.
if ($extension -ine '.kfx' -and (-not $hasEnvelope -or $extension -ceq '.Azw8')) {
    & $exe $resolvedPath
    exit $LASTEXITCODE
}

$previewExtension = if ($hasEnvelope) { '.Azw8' } else { '.azw8' }
$previewName = 'open_previewer4_{0}{1}' -f [System.Guid]::NewGuid().ToString('N'), $previewExtension
$previewPath = Join-Path ([System.IO.Path]::GetTempPath()) $previewName

try {
    Copy-Item -LiteralPath $resolvedPath -Destination $previewPath -ErrorAction Stop
    $process = Start-Process -FilePath $exe -ArgumentList ('"{0}"' -f $previewPath) -PassThru -ErrorAction Stop
    $process.WaitForExit()
    exit $process.ExitCode
}
catch {
    Write-Error "Unable to open book in Kindle Previewer: $_"
    exit 1
}
finally {
    Remove-Item -LiteralPath $previewPath -Force -ErrorAction SilentlyContinue
}
