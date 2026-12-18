# Eddy MCP

Connects DeepSeek Harness to the MCP server inside the Eddy desktop executable (`eddy.exe mcp`, stdio).

Start the Eddy app first. The MCP process attaches to its authenticated loopback control channel, so tool calls act on the same session, overlay and Windows client as the app.

Tools include eddy_observe, eddy_run_task, eddy_task_status, eddy_tasks, eddy_act, eddy_point, eddy_decide, eddy_stop and eddy_set_mode.

The server runs locally. With no running app it starts a private local brain instead.
