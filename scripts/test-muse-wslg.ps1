# Opens only the public Muse App login screen. No user credentials or production volumes.
param([string]$Image = 'relaypool:wslg-candidate')
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$policy = Join-Path $root 'deploy/chronium-seccomp.json'
$name = 'relaypool-muse-check-' + [guid]::NewGuid().ToString('N')
$container = docker run -d --name $name --user 10001:10001 --read-only --cap-drop ALL `
  --security-opt no-new-privileges:true --security-opt "seccomp=$policy" --shm-size 256m `
  --tmpfs /data:mode=0700,uid=10001,gid=10001 --tmpfs /tmp:mode=1777 `
  --tmpfs /run/relaypool:mode=0700,uid=10001,gid=10001 `
  --mount 'type=bind,source=/run/desktop/mnt/host/wslg/runtime-dir/wayland-0,target=/run/wayland-0,readonly' `
  -e RELAYPOOL_MUSE_BROWSER=/usr/bin/chromium -e RELAYPOOL_MUSE_DEVICE_LOGIN=1 `
  -e HOME=/tmp -e XDG_RUNTIME_DIR=/run/relaypool -e WAYLAND_DISPLAY=/run/wayland-0 `
  -e RELAYPOOL_LISTEN=0.0.0.0:8787 -p 127.0.0.1::8787 $Image
if ($LASTEXITCODE -or $container -notmatch '^[a-f0-9]{64}$') { throw 'Cannot start isolated Muse check' }
try {
    $address = (docker port $container 8787/tcp).Trim()
    if ($address -notmatch '^127\.0\.0\.1:\d+$') { throw 'Expected a loopback-only port' }
    $url = 'http://' + $address
    $ready = $false
    for ($i = 0; $i -lt 40; $i++) {
        try { $ready = (Invoke-RestMethod "$url/healthz" -TimeoutSec 2).ok } catch {}
        if ($ready) { break }
        Start-Sleep -Milliseconds 500
    }
    if (!$ready) { throw 'Test server unavailable' }
    $key = (docker exec $container /app/relaypool -show-api-key 2>$null | Out-String).Trim()
    if ($key -notmatch '^rp_[a-zA-Z0-9_-]+$') { throw 'Temporary account setup failed' }
    $headers = @{Authorization="Bearer $key"}
    $base = "$url/admin/accounts"
    if (@((Invoke-RestMethod $base -Headers $headers).data).Count -ne 0) { throw 'Expected an empty test database' }
    $login = Invoke-RestMethod "$base/login/start" -Headers $headers -Method Post -ContentType application/json -Body '{"provider":"muse-app","region":"global"}'
    if ($login.mode -ne 'local_browser' -or !$login.login_id) { throw 'Missing App login session' }
    $session = "$base/login/" + $login.login_id
    Start-Sleep -Seconds 5
    $result = Invoke-RestMethod $session -Headers $headers
    if ($result.status -ne 'pending') { throw 'The browser session did not remain open' }
    $processes = docker top $container -eo 'pid,args' | Out-String
    if ($processes -notmatch 'ozone-platform=wayland' -or $processes -notmatch 'type=renderer' -or $processes -match '--no-sandbox(\s|$)') { throw 'Expected sandboxed Wayland window with renderer' }
    Invoke-RestMethod "$session/cancel" -Method Post -Headers $headers | Out-Null
    if (@((Invoke-RestMethod $base -Headers $headers).data).Count -ne 0) { throw 'Abandoned login was not removed' }
    $profiles = docker exec $container ls -A /data/muse/profiles
    if ($LASTEXITCODE -or $profiles) { throw "Expected empty profile directory, got $(@($profiles).Count) entries" }
    Write-Output 'Muse App login, Wayland renderer and cancellation passed.'
} finally {
    docker container stop -t 10 $container | Out-Null
    docker container rm $container | Out-Null
}
