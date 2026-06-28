查看 FastClaw 运行日志主要有几种方式:
  
  1. 用内置命令(推荐)
  
  fastclaw daemon logs            # 默认显示最后 50 行
  fastclaw daemon logs -f         # 实时跟踪(follow)
  fastclaw daemon logs -n 200     # 显示最后 200 行
  
  这个命令底层就是对日志文件做 tail,-f 跟踪、-n 指定行数。
  
  查看 daemon 状态时也会打印日志路径:
  
  fastclaw daemon status          # 输出里有 "Logs: ..." 一行
  
  2. 直接看日志文件
  
  实际路径(本地 daemon 模式):
  
  tail -f ~/.fastclaw/logs/gateway.log
  
  注意:如果你以前台模式运行(直接 fastclaw,^C 停止),日志是直接打到终端 stdout/stderr 的,不写文件。只有 fastclaw daemon start 后台模式才会写到 gateway.log。
  
  3. 调整日志级别
  
  通过环境变量控制详细程度(internal/config/env.go):
  
  FASTCLAW_LOG_LEVEL=debug fastclaw daemon start
  # 可选值:debug / info / warn / error,默认 info
  
  4. 不同部署方式的日志位置
  
  ┌──────────────────────────┬─────────────────────────────────────────────────────────┐
  │ 部署方式                 │ 日志位置                                                │
  ├──────────────────────────┼─────────────────────────────────────────────────────────┤
  │ 本地 daemon start        │ ~/.fastclaw/logs/gateway.log                            │
  ├──────────────────────────┼─────────────────────────────────────────────────────────┤
  │ 远程 VPS(systemd --user) │ ~/.fastclaw/logs/gateway.stderr.log + journalctl --user │
  ├──────────────────────────┼─────────────────────────────────────────────────────────┤
  │ Docker                   │ docker logs <容器名>                                    │
  ├──────────────────────────┼─────────────────────────────────────────────────────────┤
  │ Kubernetes               │ kubectl logs <pod>                                      │
  └──────────────────────────┴─────────────────────────────────────────────────────────┘
  
  如果你是在调 LLM 请求,还有个专门的调试 dump:设置 FASTCLAW_DUMP_LLM 后会把原始请求写到 ~/.fastclaw/logs/llm-dump.log(见 internal/agent/loop.go)。