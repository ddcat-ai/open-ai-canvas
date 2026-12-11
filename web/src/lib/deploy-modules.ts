// 部署档位：「本档位存在的域」只有一份来源——生成物 deploy-modules.generated.ts。
//
// 编译期档位答「有没有」（这个部署装不装这个域），运行期 feature flag 答「给不给用」，
// 两道闸串联（D-27）。本模块只做前者的派生：不另建模块清单常量，也不另抄一份 key 表。
//
// 相对导入写全 .ts 后缀：node --test 不经过 vite 的 define/别名解析，只有显式后缀能加载
// （与 src/lib/asset-storage-revision.test.ts 等既有测试模块同形态）。
// @ts-expect-error -- Node 原生 TypeScript 测试运行器需要保留扩展名。
import { DEPLOY_MODULES } from "./deploy-modules.generated.ts";

/** 部署档位里的域 key（取自生成物，不另抄一份）。 */
export type DeployModuleKey = keyof typeof DEPLOY_MODULES;

/** 档位模块表：域 key → 该域是否装载。 */
export type DeployModuleMap = Readonly<Record<string, boolean>>;

/** 本次构建的档位模块表（就是生成物本身，运行期配置改不了它）。 */
export const deployModuleMap: DeployModuleMap = DEPLOY_MODULES;

/** 给定任意档位表，某域是否装载（纯函数：判据与测试可对 personal 等其它档位求值）。 */
export function moduleEnabledIn(modules: DeployModuleMap, key: string): boolean {
    return modules[key] === true;
}

/** 本档位是否装载某域：编译期常量说了算，运行期开关改不了它。 */
export function deployModuleEnabled(key: DeployModuleKey): boolean {
    return moduleEnabledIn(deployModuleMap, key);
}

/** 本档位装载的域清单（派生值：生成物里取值为 true 的 key 集合）。 */
export function deployEnabledModules(): DeployModuleKey[] {
    return (Object.keys(deployModuleMap) as DeployModuleKey[]).filter((key) => moduleEnabledIn(deployModuleMap, key));
}
