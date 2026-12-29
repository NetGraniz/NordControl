# NordControlHealth

A standalone Windows x64 TCP indicator for a local Minecraft Java server.
No runtime installation, configuration file, tokens or third-party services are required.
Windows Server 2016 or later is supported by the Go Windows runtime.

## Run

```text
NordControlHealth-win-x64.exe --backend 127.0.0.1:25566 --listen 0.0.0.0:25568
NordControlHealth-win-x64.exe --help
```

`--backend` defaults to `127.0.0.1:25566`. `--listen` is required: the program
never binds an external address implicitly. Both accept host:port, with ports
1–65535 (bracket IPv6 addresses). Keep this process running; Ctrl+C exits.
An occupied indicator port causes a clear error and nonzero exit, including
when the backend is offline at startup. The startup bind check does not listen.
Later conflicts when opening the indicator also cause a nonzero exit.

The indicator starts closed. Minecraft Java Server List Ping runs immediately
and every five seconds, sequentially, with a two-second deadline covering the
whole check. A response must contain a correctly framed status packet and valid
Minecraft status JSON (version, players and description). A plain TCP accept is
not healthy. The first success opens the indicator; two consecutive failures
close its listening socket; the next success reopens it. Accepted connections
are immediately closed without sending data. Traffic is never forwarded.
State changes and check errors are logged; successful recurring checks are not.
This measures status-protocol availability, not tick performance or world health.
The backend must have Minecraft server-list status responses enabled.

## Firewall and monitoring

Expose **only the indicator TCP port**, not the main world's backend port.
Keep the backend on loopback and leave any existing proxy monitor unchanged.
In Windows Defender Firewall with Advanced Security, create an inbound Port rule:
TCP, local port `25568`, Allow the connection, select the server's active profile,
name it `NordControlHealth`. If an upstream firewall/NAT exists, forward only
that indicator port to this machine.

In Instatus add a separate TCP monitor using your server's public address and
port `25568`. No Instatus token is used. Detection time includes the utility's
two failed checks and Instatus's own polling interval.

## Build and test

From this directory, using Go 1.24 or newer in a Windows command prompt:

```bat
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64
go test -trimpath -v ./...
go vet ./...
go build -trimpath -buildvcs=false -ldflags="-s -w" -o ../../artifacts/NordControlHealth-win-x64.exe .
set HEALTH_EXE=%CD%\..\..\artifacts\NordControlHealth-win-x64.exe
go test -trimpath -count=1 -v ./...
certutil -hashfile ../../artifacts/NordControlHealth-win-x64.exe SHA256
```

Create `artifacts` first if needed. `HEALTH_EXE` enables real executable tests
on loopback and ephemeral ports, including TCP-only and offline backends,
recovery, threshold behavior, custom ports, help and occupied-port exit codes.
It does not contact a production Minecraft server. Without that variable,
executable tests are explicitly skipped. There are no external Go modules.

Download NordControlHealth-win-x64.exe from the [combined NordControl releases](https://github.com/NetGraniz/NordControl/releases). The release version applies to all three binaries. Check SHA256SUMS.txt before installation. The [last standalone build](https://github.com/NetGraniz/NordControl/releases/tag/health-v0.1.0) remains available.
