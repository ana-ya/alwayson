# Scheduled cluster reports

Interactive text chat can schedule a live cluster report, list the current browser session's tasks, and retrieve a task by ID. For example, ask “Cluster report in 5 minutes,” then ask for the task status or result. Gemini selects the tool and supplies a delay in seconds. Go runs the task independently of the chat request.

## Operation

- Delays range from 1 second to 24 hours. The process holds up to 100 tasks and runs at most two at once. Each execution and its persistence share a two-minute timeout.
- Tasks progress through Pending, Running, Persisting and Completed, or Failed. The failure field distinguishes execution from persistence. A report remains available in the session if X-Ray persistence fails.
- The report reads nodes, pods, deployments, recent warning events and kube-system pods through the existing Kubernetes MCP gateway. Missing or failed sources are marked unavailable. Kubernetes MCP may restrict lists to an authorized namespace when cluster-wide access is unavailable. Lists are limited to five pages of 200 items per source and displayed details are capped.
- Successful reports are saved to the configured X-Ray workspace with the stable key `cluster-report:<task ID>` and a seven-day TTL. Completion requires successful persistence.
- Configure the existing `k8s` MCP server and allow `resources_list` and `events_list` if an allowlist is in use. X-Ray must be available to complete persistence. The scheduler is available with the web UI and Gemini enabled.

## Limitations

Tasks and their results are held in process memory. Pending tasks and session task history are lost on application restart. The 100-task limit includes completed and failed tasks. There is no automatic notification or cancellation. Reports reflect the data available at execution time and may be partial.

Task access is bound to the server-issued browser session. Browser session isolation is not authenticated user authorization. X-Ray notes belong to the configured shared workspace and remain subject to its access controls, including access through other authorized memory tools. Scheduling tools are available only in interactive text chat.
