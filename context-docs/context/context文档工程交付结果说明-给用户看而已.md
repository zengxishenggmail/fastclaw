这份项目 context 文档工程交付如下:
  
  产出清单
  
  根目录
  
  - PROJECT_CONTEXT.md — 总览(必读起点):项目定位、技术栈、目录地图(28 个 internal 包)、架构分层图、启动链、4 条请求数据流、6 个核心概念、「改 X 该看哪里」速查表、给 agent 的检索命令清单、命名约定
  - API_KEY_GUIDE.md — (之前那次的)API Key 验证与调用指南
  
  docs/context/(16 篇分篇 + 索引)
  
  - README.md — 分篇索引 + 使用方法 + 维护提示
  - 后端核心 6 篇:agent-runtime、http-api、auth、gateway、store、config-scope
  - 后端其他 8 篇:session、provider、channels、sandbox-runtime、skills、cron-daemon、plugin-mcp、misc
  - 前端 1 篇:frontend
  - CLI 1 篇:cli


  给下一个 AI 开发 agent 的用法
  
  让它先读 PROJECT_CONTEXT.md,再按 §7 表定位到 docs/context/ 对应分篇,用分篇末尾的 grep 命令在当前代码里确认后再改。
  
  一个诚实的提醒:行号会随代码提交漂移,文档里已说明"当作跳到这一带、落地前搜符号名核对"。建议你改动较大的模块后,顺手更新对应分篇——每篇都留了 grep 命令方便快速校准。
  