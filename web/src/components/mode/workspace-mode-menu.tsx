import { Dropdown, type MenuProps } from "antd";
import { Check, ChevronDown, ShoppingBag, Sparkles } from "lucide-react";
import { useNavigate } from "react-router";

const options = [
    { key: "/", name: "创作", detail: "画布、短剧与自由创作", icon: Sparkles, color: "text-blue-500" },
    { key: "/shop", name: "电商", detail: "商品图、详情页与带货视频", icon: ShoppingBag, color: "text-emerald-600" },
];

export function WorkspaceModeMenu({ ecommerce }: { ecommerce: boolean }) {
    const navigate = useNavigate();
    const current = options[ecommerce ? 1 : 0];
    const items: MenuProps["items"] = [
        {
            type: "group",
            label: "切换工作模式",
            children: options.map(({ key, name, detail, icon: Icon, color }) => ({
                key,
                icon: <Icon className={`size-4 ${color}`} aria-hidden />,
                label: (
                    <span className="flex min-w-40 items-center justify-between gap-3 py-1">
                        <span className="flex flex-col">
                            <strong>{name}模式</strong>
                            <small className="text-muted-foreground">{detail}</small>
                        </span>
                        {current.key === key && <Check className="size-4" aria-hidden />}
                    </span>
                ),
            })),
        },
    ];
    return (
        <Dropdown
            trigger={["click"]}
            placement="bottomRight"
            menu={{
                items,
                selectable: true,
                selectedKeys: [current.key],
                onClick: ({ key }) => {
                    if (key !== current.key) navigate(key);
                },
            }}
        >
            <button
                type="button"
                aria-haspopup="menu"
                aria-label={`切换工作模式，当前为${current.name}模式`}
                className="inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-muted px-2.5 py-1.5 text-sm font-medium text-foreground hover:bg-accent focus-visible:outline-2"
            >
                <current.icon aria-hidden className={`size-4 ${current.color}`} />
                {current.name}
                <ChevronDown aria-hidden className="size-3" />
            </button>
        </Dropdown>
    );
}
