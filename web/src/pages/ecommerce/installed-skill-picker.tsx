import { App, Select } from "antd";
import { useEffect, useState } from "react";
import { getActiveUserScope } from "@/lib/user-scope";
import { listCommerceSkillOptions, type CommerceSkillOption } from "@/services/api/commerce-skills";

export function InstalledCommerceSkillPicker({ selected, onChange, disabled }: { selected: string[]; onChange: (ids: string[]) => void; disabled?: boolean }) {
    const { message } = App.useApp();
    const [options, setOptions] = useState<CommerceSkillOption[]>([]);
    useEffect(() => {
        const scope = getActiveUserScope();
        const abort = new AbortController();
        void listCommerceSkillOptions(abort.signal)
            .then(({ skills }) => {
                if (!abort.signal.aborted && scope === getActiveUserScope()) setOptions(skills);
            })
            .catch((cause) => {
                if (!abort.signal.aborted && scope === getActiveUserScope()) message.error(cause instanceof Error ? cause.message : "技能选项加载失败");
            });
        return () => abort.abort();
    }, [message]);
    return (
        <Select
            mode="multiple"
            aria-label="已安装创作技能"
            placeholder="选择已安装创作技能（可选）"
            value={selected}
            onChange={onChange}
            disabled={disabled}
            maxCount={8}
            options={options.map((skill) => ({ value: skill.skillId, label: skill.skillName }))}
        />
    );
}
