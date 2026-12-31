import { AutoComplete, Input } from "antd";

import type { DramaCast, DramaCastKind } from "@/services/api/drama";

const suggestions: Record<DramaCastKind, string[]> = {
    character: ["人物", "宠物", "灵宠", "妖兽", "神祇", "系统"],
    prop: ["系统", "法器", "兵器", "丹药", "载具", "服饰"],
    scene: ["室内", "外景", "宗门", "秘境", "异空间"],
};

export function castCategories(kind: DramaCastKind, cast: DramaCast[]) {
    return [...new Set([...suggestions[kind], ...cast.flatMap((item) => (item.kind === kind && !item.parentId && item.category ? [item.category] : []))])];
}

export function CastCategoryInput({ values, value, onChange, disabled }: { values: string[]; value: string; onChange: (value: string) => void; disabled?: boolean }) {
    return (
        <AutoComplete className="w-full" value={value} options={values.map((name) => ({ value: name }))} onChange={onChange} disabled={disabled} allowClear filterOption={(text, option) => Boolean(option?.value.includes(text.trim()))}>
            <Input aria-label="创作分类" placeholder="选择分类，或输入自定义名称" maxLength={32} />
        </AutoComplete>
    );
}
