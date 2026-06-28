你在 VPS 上跑的话,FastClaw 是注册成 systemd 用户级服务(fastclaw-gateway.service),所以查日志有两条路子。SSH 登录 VPS 后:
  
  方式一:journalctl(推荐)
  
  # 最近 50 行
  journalctl --user -u fastclaw-gateway.service -n 50 --no-pager
  
  # 实时跟踪(类似 tail -f)
  journalctl --user -u fastclaw-gateway.service -f
  
  # 只看今天的
  journalctl --user -u fastclaw-gateway.service --since today
  
  方式二:直接看日志文件
  
  VPS 上的 systemd 服务把 stdout/stderr 分开写到两个文件:
  
  tail -n 50 ~/.fastclaw/logs/gateway.stderr.log    # 错误/大部分运行日志在这
  tail -f  ~/.fastclaw/logs/gateway.stderr.log      # 实时跟踪
  tail -n 50 ~/.fastclaw/logs/gateway.stdout.log
  
  注意:VPS 上的日志路径跟本地 macOS 不一样。本地是单个 gateway.log,VPS systemd 模式是 gateway.stdout.log + gateway.stderr.log 两个文件,大部分运行信息(包括 ERROR、迁移日志)都在 stderr.log。
  
  配套:看服务状态
  
  日志通常要和状态一起看才有意义:
  
  systemctl --user status fastclaw-gateway.service --no-pager
  
  这里有个重要的判读坑:这个服务配了 Restart=always(崩了每 5 秒重启)。如果你只用 pgrep fastclaw 看进程在不在,可能恰好抓到一个刚被拉起、马上又要崩的进程,误以为"在运行"。判断服务是否真的健康,要看:
  
  - systemctl status 显示 active (running),而不是 activating (auto-restart)
  - journalctl 里没有反复刷同一条 ERROR
  - 如果看到 activating (auto-restart) 或重启计数不断累加 → 就是 crash-loop,赶紧翻日志找报错
  
  调日志级别
  
  如果信息不够详细,可以调高级别后重启服务。FASTCLAW_LOG_LEVEL 支持 debug / info / warn / error(默认 info)。这个环境变量需要写到 systemd
  单元文件(~/.config/systemd/user/fastclaw-gateway.service)里,改完 systemctl --user daemon-reload && systemctl --user restart fastclaw-gateway.service。