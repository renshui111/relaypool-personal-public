# No host accounts or production volumes. Stop before any human consent.
param([string]$Image="relaypool:google-oauth-check",[switch]$Console,[switch]$DetailOnly,[switch]$PublicLogin)
$ErrorActionPreference="Stop"
$container=docker run -d --rm --read-only --cap-drop ALL --security-opt no-new-privileges:true --tmpfs /data:mode=0700,uid=10001,gid=10001 --tmpfs /tmp:mode=1777 --tmpfs /run/relaypool:mode=0700,uid=10001,gid=10001 -e RELAYPOOL_GROK_OAUTH_CLIENT_ID=synthetic-client -p 127.0.0.1::8787 $Image
if ($LASTEXITCODE -or $container -notmatch '^[a-f0-9]{64}$'){throw "test container unavailable"}
try {
 $addr=(docker port $container 8787/tcp).Trim()
 if ($addr -notmatch '^127\.0\.0\.1:\d+$'){throw "test server must be on loopback"}
 $base="http://$addr/admin/accounts"
 $ready=$false
 for ($i=0;$i -lt 30;$i++){
  try{$ready=(Invoke-RestMethod "http://$addr/healthz" -TimeoutSec 2).ok}catch{}
  if($ready){break}
  Start-Sleep -Milliseconds 350
 }
 if(!$ready){throw "test container unhealthy"}
 $key=(docker exec $container /app/relaypool -show-api-key 2>$null|Out-String).Trim()
 if($key -notmatch '^rp_[a-zA-Z0-9_-]+$'){throw "temporary login unavailable"}
 $headers=@{Authorization="Bearer $key"}
 if($Console -or $DetailOnly){
  $previous=@{}
  foreach($suffix in @('KEY_FILE','BASE','VERIFY','PROVIDERS','HUAWEI')){
   $name="RELAYPOOL_SMOKE_$suffix"
   $previous[$name]=[Environment]::GetEnvironmentVariable($name)
  }
  try{
   $env:RELAYPOOL_SMOKE_KEY_FILE='-'
   $env:RELAYPOOL_SMOKE_BASE="http://$addr"
   $env:RELAYPOOL_SMOKE_VERIFY='1'
   $env:RELAYPOOL_SMOKE_PROVIDERS=if($DetailOnly){'0'}else{'1'}
   $env:RELAYPOOL_SMOKE_HUAWEI=$env:RELAYPOOL_SMOKE_PROVIDERS
   $key | node (Join-Path $PSScriptRoot 'personal-smoke.mjs')
   if($LASTEXITCODE){throw "console smoke failed"}
  }finally{
   foreach($name in $previous.Keys){[Environment]::SetEnvironmentVariable($name,$previous[$name])}
  }
  if($DetailOnly){return}
 }
 if($PublicLogin){
  $failed=@()
  foreach($family in @('workbuddy','officeace','codex','muse-code','muse-app')){
   $region=if($family -in @('codex','muse-code','muse-app')){'global'}else{'cn'}
   $body=@{provider=$family;region=$region}|ConvertTo-Json
   try{
    $login=Invoke-RestMethod "$base/login/start" -Method Post -Headers $headers -ContentType application/json -Body $body -TimeoutSec 45
    if(!$login.login_id -or ([uri]$login.auth_url).Scheme -ne 'https'){throw "invalid URL"}
    Invoke-RestMethod "$base/login/$($login.login_id)/cancel" -Headers $headers -Method Post|Out-Null
    if(@((Invoke-RestMethod $base -Headers $headers).data).Count -ne 0){throw "pending account retained"}
    Write-Output "$family public login start and cancellation passed"
   }catch{
    $failed+=$family
    Write-Warning "$family public login unavailable (HTTP $([int]$_.Exception.Response.StatusCode))"
   }
  }
  if($failed.Count){throw "Unavailable public login starts: $failed"}
 }
 # These channels generate their authorization URL locally. Never visit it.
 foreach($item in @(
  @('grok','global','auth.x.ai'),@('openrouter','global','openrouter.ai'),
  @('trae','cn','www.trae.cn'),@('trae-intl','global','www.trae.ai'),
  @('qoder','cn','qoder.com.cn'),@('qoder','global','qoder.com'),
  @('claude','global','claude.ai'),@('codearts','cn','codearts.huaweicloud.com')
 )){
  $family,$region,$domain=$item
  $body=@{provider=$family;region=$region}|ConvertTo-Json
  $login=Invoke-RestMethod "$base/login/start" -Method Post -Headers $headers -ContentType application/json -Body $body
  $url=[uri]$login.auth_url
  if(!$login.login_id -or $url.Scheme -ne "https" -or $url.Host -ne $domain){throw "unexpected login URL for $family"}
  if($family -in @('claude','trae','trae-intl','openrouter','grok') -and ([uri]$login.callback_url).Port -ne ([uri]$base).Port){throw "wrong callback port for $family"}
  Invoke-RestMethod "$base/login/$($login.login_id)/cancel" -Headers $headers -Method Post|Out-Null
  if(@((Invoke-RestMethod $base -Headers $headers).data).Count -ne 0){throw "pending account retained"}
  Write-Output "$family $region authorization URL and cancellation passed"
 }
 foreach($family in @('gemini','antigravity')){
  $body=@{provider=$family;region="global"}|ConvertTo-Json
  $login=Invoke-RestMethod "$base/login/start" -Method Post -Headers $headers -ContentType application/json -Body $body
  $url=[uri]$login.auth_url
  if($login.mode -ne "google_code" -or !$login.login_id -or $url.Scheme -ne "https" -or $url.Host -ne "accounts.google.com" -or $url.Query -notmatch 'code_challenge_method=S256'){throw "no Google PKCE URL for $family"}
  $session="$base/login/"+$login.login_id
  if((Invoke-RestMethod $session -Headers $headers).status -ne "pending"){throw "not waiting for Google"}
  Invoke-RestMethod "$session/cancel" -Headers $headers -Method Post|Out-Null
  if(@((Invoke-RestMethod $base -Headers $headers).data).Count -ne 0){throw "pending account retained"}
  $left=docker exec $container find /tmp -name 'relaypool-google-*'
  if($LASTEXITCODE -or $left){throw "temporary profile retained"}
  Write-Output "$family Google Cloud CLI sign-in URL, PKCE, polling, cancellation and cleanup passed"
  $body=@{provider=$family;region="global";client_id="synthetic";client_secret="test-only"}|ConvertTo-Json
  $login=Invoke-RestMethod "$base/login/start" -Method Post -Headers $headers -ContentType application/json -Body $body
  if($login.mode -ne "callback" -or $login.callback_url -ne "http://$addr/auth/callback" -or $login.auth_url -match 'test-only'){throw "invalid callback for $family"}
  Invoke-RestMethod "$base/login/$($login.login_id)/cancel" -Headers $headers -Method Post|Out-Null
  if(@((Invoke-RestMethod $base -Headers $headers).data).Count -ne 0){throw "pending account retained"}
  Write-Output "$family custom OAuth client and mapped port passed"
 }
}finally{
 docker container stop -t 8 $container|Out-Null
}
