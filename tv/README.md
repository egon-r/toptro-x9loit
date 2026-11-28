# tv — TV-style channels on the projector itself

The projector's stock browser ("Custom Web App" slot) loads one page from a
small service that runs on the projector. The page lists channels, and for
each one asks YouTube for the live stream and plays it full-screen with the
remote. No other machine is involved.

```
tools/build-x9tv.sh && tools/install-x9tv.sh     # build for ARMv7, install, start
```

## Remote

| Key | While watching | In the channel list |
|---|---|---|
| Right / Up | next channel | move |
| Left / Down | previous channel | move |
| OK | open the channel list | tune |
| Back | open the channel list | close |
| Up / Down | in the list: move the highlight (Right/Left work too) | |
| Home | stock home screen | |

The channel banner fades after a few seconds. The last channel is restored on
start, and a dropped stream re-tunes by itself.

## Autostart

The service launches the channel page itself: at boot (whenever the projector
is actually switched on with POWER) and every time it wakes from standby, so
switching the projector on lands on TV. It keeps asking the firmware until the
page confirms it is showing (`autostart.go`); the firmware ignores the request
for some seconds after a wake. Pressing Home leaves the TV and nothing brings
it back until the next wake — there is no home-screen icon, because the stock
home screen's app list is on the read-only system partition. `-autostart=false`
disables it for development.

## Channels

`channels.json`, one entry per channel:

```json
{ "name": "TBS NEWS DIG", "lang": "JP", "type": "youtube", "id": "Anr15FA9OCI" }
{ "name": "Example",      "lang": "EN", "type": "hls",      "url": "https://example.com/live.m3u8" }
```

`lang` is shown next to the channel in the list.

`youtube` entries are live streams (24-hour news channels keep the same video
id for months; a stream that has ended shows YouTube's reason on screen).
`hls` entries are played as they are. Edit the file, rebuild, reinstall.

## How it works

- `main.go` (Go, one static binary with the page embedded) serves `web/` and
  `channels.json` on `127.0.0.1:8090`, and answers `POST /api/player` by asking
  YouTube's player API for the stream's HLS address. The page cannot make that
  request itself: YouTube rejects it when a browser's `Origin` header is
  present, so the service makes it without one. Nothing is proxied; the video
  is fetched by the projector directly from YouTube.
- `web/index.html` (plain ES5, `hls.js`) is the channel page.
- The stock browser plays H.264 only through hls.js/Media Source, not from a
  plain `<video src>`, and refuses to leave its own address — which is why the
  channel page talks to `127.0.0.1` and not to YouTube's website.
- YouTube is reached over IPv4 only. On this network YouTube flags the IPv6
  range with "Sign in to confirm you're not a bot" (every client, yt-dlp
  included) while IPv4 answers normally.

## Setup on a projector

One-time, as root over SSH (settings are read at browser start, so power-cycle
afterwards):

```sh
cat > /cusdata/app/Sraf/config/H5_FOR_CUST_APP_1.json <<'J'
{
  "AppID":"H5_FOR_CUST_APP_1",
  "HomeUrl":"http://127.0.0.1:8090/",
  "EnableCORS":"1",
  "TabHeight":"1080",
  "TabWidth":"1920",
  "MaxSecondsHideMouseIfNoAction":"10",
  "EnableSpatialNavigation":"1",
  "CursorEnabled":"0"
}
J
chcon user_u:object_r:config_file /cusdata/app/Sraf/config/H5_FOR_CUST_APP_1.json
chmod 664 /cusdata/app/Sraf/config/H5_FOR_CUST_APP_1.json
```

`/cusdata/app/Sraf/config/` overlays the read-only stock browser settings in
`/3rd/sraf/config/`. The boot hook (`exploit/root-payload/dst-launcher.sh`)
starts the service if `/data/customer/smcast/x9/x9tv` exists.

SELinux notes that cost time once: files labelled `bin_exec` cannot be written
or replaced in place — stage a new file elsewhere on `/data`, label it, delete
the old one and rename (what `install-x9tv.sh` does); and the firmware has no
CA bundle, so `cacert.pem` is embedded.

## Development

`tools/x9-shot.py` grabs a frame of the projection through the keystone camera
(see its header), which is the only way to see the screen remotely.
