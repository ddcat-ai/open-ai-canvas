import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

function readSource(relative: string) {
    return readFileSync(resolve(import.meta.dir, "..", relative), "utf8");
}
function compactSource(source: string) {
    return source.replace(/\s+/g, " ").trim();
}

/**
 * 技能浏览/使用对登录用户开放，安装/加入/卸载/编辑/删除/上传/分类管理仍仅管理员。
 * 这里锁定真实的组件门禁：普通用户看得到入口与详情，但渲染分支里没有管理按钮。
 */
describe("skill entry visibility", () => {
    test("sidebar and command palette use the view-only capability", () => {
        const sidebar = readSource("src/components/layout/workspace-sidebar-nav.tsx");
        const palette = readSource("src/components/layout/workspace-command-palette.tsx");
        expect(sidebar).toContain("useCanViewSkills");
        expect(sidebar).toContain('canUseSkills ? [{ ...toolItem("skills", "/skills", t)');
        expect(palette).toContain("useCanViewSkills");
        expect(palette).toContain('...(canUseSkills ? [toolEntry("skills", "/skills")] : [])');
        // 侧栏与命令面板只负责可见性，不承担管理判断。
        expect(sidebar).not.toContain("useCanManageSkills");
        expect(palette).not.toContain("useCanManageSkills");
    });

    test("router keeps browsing behind login while the editor stays administrator-only", () => {
        const router = readSource("src/router.tsx");
        expect(router).toContain('path: "/skills", element: <RequireAuth>');
        expect(router).toContain('path: "/skills/:skillId/edit", element: <RequireSkillAdmin>');
    });

    test("the admin workspace guard uses the management capability", () => {
        const guard = compactSource(readSource("src/components/auth/require-skill-admin.tsx"));
        expect(guard).toContain("useCanManageSkills()");
        expect(guard).toContain("技能管理仅供管理员操作");
    });
});

describe("skill detail and library page management controls", () => {
    test("detail hides sync/edit/workbench/join actions for non-managers", () => {
        const drawer = compactSource(readSource("src/pages/skills/skill-detail-drawer.tsx"));
        expect(drawer).toContain("canManage: boolean;");
        expect(drawer).toContain('{canManage && skill.sourceType === "github" && skill.isOwner ? (');
        expect(drawer).toContain('{canManage && skill.isOwner ? ( <Tooltip title="编辑名称');
        expect(drawer).toContain("{canManage && skill.isOwner ? ( <Button icon={<Pencil");
        expect(drawer).toContain("{canManage ? ( <Button type={skill.isAdded");
        // 收藏是用户自己的使用偏好，登录用户保留。
        expect(drawer).toContain("<Button loading={mutating} icon={<Heart");
    });

    test("library page gates install, recommendation and category management entrances", () => {
        const page = compactSource(readSource("src/pages/skills/index.tsx"));
        expect(page).toContain("const canManageSkills = useCanManageSkills()");
        expect(page).toContain("canManageSkills ? ( <> <Button icon={<Sparkles");
        expect(page).toContain('canManageSkills && (scope === "created" || scope === "public") ? ( <Button type="primary"');
        expect(page).toContain('canManageSkills ? ( <Tooltip title="新建分类">');
        expect(page).toContain("canCategorize={canManageSkills && isLibraryScope}");
        expect(page).toContain("canManage={canManageSkills}");
        // 写操作处理函数自身也先检查管理权限，避免绕过隐藏按钮。
        expect(page).toContain("const toggleAdded = async (skill: Skill) => { if (!canManageSkills || skill.isOwner) return;");
        expect(page).toContain("const confirmDelete = (skill: Skill) => { if (!canManageSkills) return;");
        expect(page).toContain("const saveLibraryCategory = async () => { if (!canManageSkills) return;");
    });

    test("skill card renders the join toggle and management menu only for managers", () => {
        const page = compactSource(readSource("src/pages/skills/index.tsx"));
        expect(page).toContain(') : canManage ? ( <div className="skill-tile-corner">');
        expect(page).toContain('{canManage ? ( <div className="skill-tile-actions">');
        expect(page).toContain("canManageSkills && !libraryCategories.length && libraryCategoryList ? (");
    });
});

describe("canvas agent skill entrances", () => {
    test("installed skill catalog and pinning stay available while install/market UI is admin-only", () => {
        const panel = readSource("src/components/canvas/canvas-cloud-agent-panel.tsx");
        const settings = compactSource(readSource("src/components/canvas/canvas-cloud-agent-settings.tsx"));
        const modal = compactSource(readSource("src/components/canvas/canvas-agent-skill-library-modal.tsx"));
        // 面板：目录/固定用 view 能力，安装写操作与管理 UI 用 manage 能力。
        expect(panel).toContain("const canUseSkills = useCanViewSkills();");
        expect(panel).toContain("const canManageSkillsState = useCanManageSkills();");
        expect(panel).toContain("canManage={canManageSkillsState}");
        expect(panel).toContain("if (!canManageSkills()) return;");
        expect(panel).toContain("if (!canManageSkills() || running || busy");
        expect(panel).toContain('presets: definition.key === "frequent" || !canManageSkillsState ? []');
        // 设置页隐藏市场页签与按行业安装入口。
        expect(settings).toContain('{canManage ? <TabButton theme={theme} active={tab === "market"} label="Skill 市场"');
        expect(settings).toContain('{canManage ? ( <button type="button" className="canvas-agent-setting-row mt-3');
        // 技能库弹层默认进入已安装页，市场分类与安装按钮只对管理员渲染。
        expect(modal).toContain('const [tab, setTab] = useState<SkillLibraryTab>(canManage ? "market" : "installed");');
        expect(modal).toContain('{canManage ? ( <div className="canvas-agent-skill-library-category-group">');
        expect(modal).toContain(') : canManage ? ( <Button size="small" icon={<Plus');
    });

    test("welcome page and recommendations are install entrances gated to managers", () => {
        const welcome = compactSource(readSource("src/components/canvas/canvas-agent-welcome.tsx"));
        const recommendations = compactSource(readSource("src/components/skills/skill-recommendations-modal.tsx"));
        expect(welcome).toContain("const canManageSkills = useCanManageSkills();");
        expect(welcome).toContain("const suggestRecommendations = canManageSkills &&");
        expect(recommendations).toContain("useCanManageSkills()");
    });
});

describe("projects, drama and creation skill usage for logged-in users", () => {
    test("drama/project skill pickers use the view capability", () => {
        for (const relative of ["src/pages/projects/prompt-skill.tsx", "src/pages/projects/step-settings.tsx", "src/pages/projects/asset-scheme.tsx", "src/pages/create/index.tsx"]) {
            const source = readSource(relative);
            expect(source).toContain("useCanViewSkills");
            expect(source).not.toContain("useCanManageSkills");
        }
    });

    test("ecommerce planner keeps the read-only installed picker for ordinary users", () => {
        const picker = readSource("src/pages/ecommerce/skill-picker.tsx");
        expect(picker).toContain("const allowed = useCanManageSkills();");
        expect(picker).toContain("<InstalledCommerceSkillPicker");
    });
});
