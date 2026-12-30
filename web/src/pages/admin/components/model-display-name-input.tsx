import { useMemo, useState } from "react";
import { AutoComplete, type AutoCompleteProps } from "antd";
import { useAdminContext } from "../admin-context";
import { useConfigStore } from "@/stores/use-config-store";
import { displayGroupComparator } from "@/lib/model-display-order";

export function ModelDisplayNameInput({ field, onSearch, onFocus, onOpenChange, ...props }: Omit<AutoCompleteProps, "options" | "filterOption"> & { field: "category" | "displayName" }) {
    const { references } = useAdminContext();
    const [search, setSearch] = useState("");
    const order = useConfigStore((state) => state.config.displayGroupOrder);
    const options = useMemo(() => {
        const ranks = field === "category" ? order : [];
        const names = references.channels.flatMap((item) => (field === "category" ? item.modelCategories : item.modelDisplayNames) ?? []);
        return [...new Set([...ranks, "未分类", ...names])].sort(displayGroupComparator(ranks)).map((value) => ({ value }));
    }, [field, order, references.channels]);
    return (
        <AutoComplete
            {...props}
            options={options}
            filterOption={(_, option) => Boolean(option?.value.toLowerCase().includes(search.trim().toLowerCase()))}
            onSearch={(value) => {
                setSearch(value);
                onSearch?.(value);
            }}
            onFocus={(event) => {
                setSearch("");
                onFocus?.(event);
            }}
            onOpenChange={(open) => {
                if (open) setSearch("");
                onOpenChange?.(open);
            }}
            allowClear
        />
    );
}
