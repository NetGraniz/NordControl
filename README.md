# NordControl

Check server status, read logs and run Minecraft console commands through MCP or a Windows app on Paper, Folia and Velocity.

## Install

1. Download [NordControl-0.3.2.jar](https://github.com/NetGraniz/NordControl/releases/download/v0.3.2/NordControl-0.3.2.jar).
2. Stop your Paper or Folia server or Velocity proxy. Put the JAR in its `plugins` folder. Remove any older NordControl JAR.
3. Start it to create the settings files. Use the same JAR on each platform and configure each installation separately.

Supports Minecraft 26.3. The plugin requires Java 21 or newer. Use the Java version required by your server.

## Connect a client

1. Open `plugins/NordControl/config.json` on the machine you want to manage. Each installation generates its own private `token`.
2. In your MCP client, use `http://127.0.0.1:8765/mcp` for Paper or Folia, or `http://127.0.0.1:8766/mcp` for Velocity.
3. Set the HTTP header `Authorization: Bearer <token>` using the generated value. Ask the client to list online players.

**Anyone with the token and access to the endpoint can run Minecraft console commands.** Keep `bindAddress` set to `127.0.0.1`. For remote access, follow the [SSH tunnel instructions](CONNECTING.md). See [security settings](SECURITY.md).

Prefer a Windows app? Get NordControlUi from [NordControl releases](https://github.com/NetGraniz/NordControl/releases) on the server PC. The plugin, UI and Health share one release version going forward. Earlier standalone downloads remain available for [UI](https://github.com/NetGraniz/NordControl/releases/tag/ui-v0.3.2) and [Health](https://github.com/NetGraniz/NordControl/releases/tag/health-v0.1.0). Open **Settings** and select the plugin's `config.json` for each platform.

Utility sources: [NordControlUi](tools/NordControlUi/) and
[NordControlHealth](tools/NordControlHealth/). NordControlHealth exposes a separate
TCP indicator after a valid Minecraft Java status response, for external TCP
monitoring. Only the indicator port needs external access; keep the main world
backend on loopback. See its README for build, startup and firewall instructions.

## Permissions and settings

- `nordcontrol.admin` allows `/nordcontrol status` and `/nordcontrol reload`. Operators have it by default on Paper and Folia. Grant it separately on Velocity.
- Reload after changing the token or allowed addresses. Restart after changing `enabled`, `bindAddress` or `port`. Give each instance on the same machine a different port.
- Check `audit.jsonl` in the plugin folder to see which commands clients ran.

## License

Current development and new releases are licensed under [GNU GPL v3.0 only](LICENSE).
