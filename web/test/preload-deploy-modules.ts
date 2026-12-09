// 部署档位常量的测试垫片。
//
// `__M_<模块>` 是 vite.config.ts 的 define 注入的**构建期**常量（见
// web/src/lib/deploy-modules.generated.ts 与 vite.config.ts 的 define 段）：
// Vite 打包时把它们替换成字面量，运行时不存在。
//
// Bun 的测试运行器不经过 Vite，源码里的 `__M_DRAMA__` 之类的自由变量会落到
// 全局作用域——没定义就是 ReferenceError（`__M_DRAMA__ is not defined`），
// 于是任何加载到这些模块的用例会红。Vite 构建产物不受影响：那里已被字面量替换。
//
// 值取自生成物本身（不手抄常量列表）：测试跑的是签入档位（full），与
// `bun run build` 的默认产物一致。真要验证「关掉某模块」的形态，由
// deploy-profile 生成器产出对应档位后再构建，不在单测里模拟。
import { DEPLOY_MODULES } from "@/lib/deploy-modules.generated";

const globals = globalThis as unknown as Record<string, unknown>;
for (const [module, enabled] of Object.entries(DEPLOY_MODULES)) {
    // 常量名带尾部双下划线：`__M_DRAMA__`（vite.config.ts 的 define 键同名）。
    globals[`__M_${module.toUpperCase()}__`] = enabled;
}
