import { ArrowUpRight, Clapperboard, Image, PanelsTopLeft, Sparkles, Video, type LucideIcon } from "lucide-react";
import { Link } from "react-router";

import { useUserStore } from "@/stores/use-user-store";
import "./creation-studio-entrypoints.css";

type Entry = { title: string; description: string; to: string; label: string; icon: LucideIcon; featured?: boolean };

export function CreationStudioEntrypoints() {
    const features = useUserStore((state) => state.features);
    const entries: Entry[] = [];
    if (features.ecommerceEnabled && features.ecommerceVideoEnabled && features.videoWorkbenchEnabled) {
        entries.push({ title: "爆款策划", description: "从商品图片出发，确认卖点、编写剧本，再制作视频。", to: "/ecommerce?kind=video", label: "商品视频", icon: Sparkles, featured: true });
    }
    if (features.ecommerceEnabled) {
        entries.push({ title: "商品视觉", description: "主图、细节与场景，让一组图片说清商品价值。", to: "/ecommerce?kind=image", label: "商品图片", icon: Image });
    }
    if (features.videoWorkbenchEnabled) {
        entries.push({ title: "视频工作台", description: "选择模型与参考素材，开始你的下一个动态画面。", to: "/toolbox/video", label: "视频创作", icon: Video });
    }
    if (features.shortDramaEnabled) {
        entries.push({ title: "短剧工作室", description: "从故事到角色与分镜，在同一个项目里继续创作。", to: "/projects", label: "故事创作", icon: Clapperboard });
    }
    entries.push({ title: "自由画布", description: "把想法、素材与生成结果连接在一起。", to: "/canvas", label: "无限空间", icon: PanelsTopLeft });

    return (
        <section className="creation-studio-entrypoints" aria-labelledby="studio-entrypoints-title">
            <header className="creation-studio-entrypoints-heading">
                <div>
                    <span>创作工具箱</span>
                    <h2 id="studio-entrypoints-title">让创意找到合适的起点</h2>
                </div>
                <p>选择一个方向，继续你的创作。</p>
            </header>
            <div className="creation-studio-entrypoints-grid">
                {entries.map(({ title, description, to, label, icon: Icon, featured }) => (
                    <Link key={to} to={to} className={`creation-studio-entrypoint${featured ? " is-featured" : ""}`}>
                        <div className="creation-studio-entrypoint-top">
                            <span className="creation-studio-entrypoint-icon">
                                <Icon aria-hidden="true" />
                            </span>
                            <span>{label}</span>
                            <ArrowUpRight aria-hidden="true" />
                        </div>
                        <h3>{title}</h3>
                        <p>{description}</p>
                    </Link>
                ))}
            </div>
        </section>
    );
}
