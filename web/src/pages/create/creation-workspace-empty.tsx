// 创作页空态：横幅、推荐提示词与精选作品。

import { useAppearanceStore } from "@/stores/use-appearance-store";
import type { CreationMode } from "./creation-assets";
import { ArrowRight, ArrowUp, ChevronDown, Clapperboard, FileText, Image as ImageIcon, Blocks, Bookmark, FolderOpen, Plus } from "lucide-react";
import { Button, Popover } from "antd";
import { useReducedMotion } from "motion/react";
import { useEffect, useMemo, useState } from "react";
import { Link, useNavigate } from "react-router";
import { ProjectPreview } from "@/components/canvas/canvas-project-card";
import { RelativeTime } from "@/components/ui/product/relative-time";
import { curatedInspirations, inspirationSourceOf, inspirationSources } from "@/lib/inspirations/catalog";
import { useSkillLibraryAccess } from "@/lib/skill-access";
import { workspacePath } from "@/lib/workspace-routes";
import { useUserStore } from "@/stores/use-user-store";
import { modeLabels } from "./creation-types";
import { useRecentCanvases } from "./creation-recent-canvases";
import { useTranslation } from "react-i18next";
import { translate } from "@/i18n";

export const creationEmptyBannerFrames = [
    {
        src: "/short-drama-styles/cyberpunk-neon.jpg",
        get caption() {
            return translate("create.empty.frameNeon");
        },
    },
    {
        src: "/short-drama-styles/suspense-noir.jpg",
        get caption() {
            return translate("create.empty.frameAlley");
        },
    },
    {
        src: "/short-drama-styles/retro-hong-kong.jpg",
        get caption() {
            return translate("create.empty.frameRooftop");
        },
    },
];

export function CreationEmptyBanner() {
    const { t } = useTranslation();
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    return (
        <div className="creation-empty-art" aria-hidden="true">
            {creationEmptyBannerFrames.map((frame, index) => (
                <figure key={frame.caption} className={`creation-empty-art-frame ${index === 1 ? "is-main" : index === 0 ? "is-back" : "is-front"}`}>
                    <img src={frame.src} alt="" />
                    <span>{frame.caption}</span>
                </figure>
            ))}
            <span className="creation-empty-art-caption">
                <span>{brandName}</span>
                {t("create.empty.bannerTagline")}
            </span>
        </div>
    );
}

export const creationEmptySuggestions: Array<{ mode: CreationMode; icon: typeof Clapperboard; title: string; hint: string; prompt: string; openLibrary?: boolean; requiresSkills?: boolean }> = [
    {
        mode: "video",
        icon: Clapperboard,
        get title() {
            return translate("create.empty.suggest.firstShotTitle");
        },
        get hint() {
            return translate("create.empty.suggest.firstShotHint");
        },
        prompt: "雨夜天台，镜头缓缓推近霓虹灯牌下的主角，她回眸看向镜头，强对比电影感布光",
    },
    {
        mode: "image",
        icon: ImageIcon,
        get title() {
            return translate("create.empty.suggest.referenceTitle");
        },
        get hint() {
            return translate("create.empty.suggest.referenceHint");
        },
        prompt: "",
        openLibrary: true,
    },
    {
        mode: "text",
        icon: FileText,
        get title() {
            return translate("create.empty.suggest.storyTitle");
        },
        get hint() {
            return translate("create.empty.suggest.storyHint");
        },
        prompt: "帮我续写一个短剧故事，先聊聊剧情走向：",
    },
    {
        mode: "video",
        icon: Blocks,
        requiresSkills: true,
        get title() {
            return translate("create.empty.suggest.skillTitle");
        },
        get hint() {
            return translate("create.empty.suggest.skillHint");
        },
        prompt: "调用分镜技能，帮我规划这个镜头的拍摄方案：",
    },
];

type BentoSpotlightSlide = {
    id: string;
    tag: string;
    title: string;
    desc: string;
    cover: string;
    to: string;
};

const BENTO_SKILLS: Array<{ title: string; mode: CreationMode; cover: string; prompt: string }> = [
    {
        title: "人物三视图",
        mode: "image",
        cover: "/skill-covers/character-choice.webp",
        prompt: "生成角色三视图（正、侧、背同尺度全身设定与头肩特写），人物身份特征保持一致：",
    },
    {
        title: "分镜九宫格",
        mode: "image",
        cover: "/skill-covers/shot-board.webp",
        prompt: "生成同一场景的多机位分镜九宫格，冻结动作只改变镜头方位、高度和景别：",
    },
    {
        title: "商品卖点",
        mode: "image",
        cover: "/skill-covers/product-opening.webp",
        prompt: "围绕商品核心卖点设计高质感主图套系与光影氛围：",
    },
    {
        title: "短剧叙事",
        mode: "text",
        cover: "/skill-covers/series-pitch.webp",
        prompt: "帮我策划一个短剧故事大纲并拆分第 1 集的分场与核心冲突：",
    },
];

type CreationSuggestionsProps = {
    studio?: boolean;
    onStartPrompt: (mode: CreationMode, prompt: string) => void;
    onOpenLibrary: () => void;
    onRequireLogin?: () => void;
};

type StudioTile = { id: string; title: string; subtitle: string; cover: string; to: string };

function StudioTools({ slides, studioTiles, onStartPrompt, onOpenLibrary, canUseSkills }: Pick<CreationSuggestionsProps, "onStartPrompt" | "onOpenLibrary"> & { slides: BentoSpotlightSlide[]; studioTiles: StudioTile[]; canUseSkills: boolean }) {
    const { t } = useTranslation();
    const [videoTools, setVideoTools] = useState(false);

    const highlights = slides.filter((slide) => slide.id !== "canvas").slice(0, 2);
    const canvas = slides.find((slide) => slide.id === "canvas")!;
    if (highlights.length < 2) highlights.push(canvas);
    const shortcuts = studioTiles.filter((tile) => !highlights.some((slide) => slide.to === tile.to));
    if (!highlights.includes(canvas)) shortcuts.unshift({ id: canvas.id, title: canvas.tag, subtitle: canvas.desc, cover: canvas.cover, to: canvas.to });
    return (
        <section className="studio-tools" aria-label={t("create.empty.suggestLabel")}>
            <nav className="studio-shortcuts" aria-label={t("create.empty.suggestLabel")}>
                {studioTiles.map((tile) => (
                    <Link key={tile.id} to={workspacePath(tile.to)}>
                        {tile.title}
                    </Link>
                ))}
                {canUseSkills ? <Link to={workspacePath("/skills")}>{t("nav.tools.skills")}</Link> : null}
            </nav>
            <div className="studio-tool-tabs" role="group" aria-label={t("create.studio.tools")}>
                <button type="button" aria-pressed={!videoTools} onClick={() => setVideoTools(false)}>
                    {t("create.studio.tools")}
                </button>
                <button type="button" aria-pressed={videoTools} onClick={() => setVideoTools(true)}>
                    {t("create.studio.video")}
                </button>
            </div>
            {videoTools ? (
                <div className="studio-video-tools">
                    {creationEmptySuggestions
                        .filter((item) => item.mode === "video" && (!item.requiresSkills || canUseSkills))
                        .map((item) => (
                            <button type="button" className="studio-tool" key={item.title} onClick={() => onStartPrompt(item.mode, item.prompt)}>
                                <item.icon aria-hidden />
                                <span>
                                    <strong>{item.title}</strong>
                                    <small>{item.hint}</small>
                                </span>
                            </button>
                        ))}
                    {studioTiles
                        .filter((tile) => tile.id === "video-workbench" || tile.id === "projects")
                        .map((tile) => (
                            <Link className="studio-tool" key={tile.id} to={workspacePath(tile.to)}>
                                <img src={tile.cover} alt="" />
                                <span>
                                    <strong>{tile.title}</strong>
                                    <small>{tile.subtitle}</small>
                                </span>
                            </Link>
                        ))}
                </div>
            ) : (
                <div className="studio-tools-body">
                    <div className="studio-featured">
                        {highlights.map((slide) => (
                            <Link className="studio-feature" key={slide.id} to={workspacePath(slide.to)}>
                                <img src={slide.cover} alt="" />
                                <strong>{slide.tag}</strong>
                                <small>{slide.desc}</small>
                            </Link>
                        ))}
                    </div>
                    <div className="studio-tool-grid">
                        {BENTO_SKILLS.map((item) => (
                            <button className="studio-tool" type="button" key={item.title} onClick={() => onStartPrompt(item.mode, item.prompt)}>
                                <img src={item.cover} alt="" />
                                <strong>{item.title}</strong>
                            </button>
                        ))}
                        {creationEmptySuggestions
                            .filter((item) => item.mode !== "video")
                            .slice(0, Math.max(0, 4 - shortcuts.length))
                            .map((item) => (
                                <button className="studio-tool" type="button" key={item.title} onClick={() => (item.openLibrary ? onOpenLibrary() : onStartPrompt(item.mode, item.prompt))}>
                                    <item.icon aria-hidden />
                                    <span>
                                        <strong>{item.title}</strong>
                                        <small>{item.hint}</small>
                                    </span>
                                </button>
                            ))}
                        {shortcuts.slice(0, 4).map((tile) => (
                            <Link className="studio-tool" key={tile.id} to={workspacePath(tile.to)}>
                                <img src={tile.cover} alt="" />
                                <span>
                                    <strong>{tile.title}</strong>
                                    <small>{tile.subtitle}</small>
                                </span>
                            </Link>
                        ))}
                    </div>
                </div>
            )}
        </section>
    );
}

export function CreationEmptySuggest({ studio, onStartPrompt, onOpenLibrary, onRequireLogin }: CreationSuggestionsProps) {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const reducedMotion = useReducedMotion();
    const features = useUserStore((state) => state.features);
    const canUseSkills = useSkillLibraryAccess();
    const { userId, sessionHydrated, canvasHydrated, recentProjects, creating, preload, createCanvas } = useRecentCanvases(onRequireLogin || onOpenLibrary);

    const slides = useMemo<BentoSpotlightSlide[]>(() => {
        const list: BentoSpotlightSlide[] = [];
        if (features.shortDramaEnabled) {
            list.push({
                id: "drama",
                tag: "短剧制作工作台",
                title: "一站成片 · 从小说到成片",
                desc: "智能分段 · 造型锁定 · 精修画布与剪映导出",
                cover: "/short-drama-styles/space-opera.jpg",
                to: "/projects",
            });
        }
        list.push({
            id: "canvas",
            tag: "自由无限画布",
            title: "节点编排 · 视频复刻与预演",
            desc: "多模型串联 · 3D 导演台 · 姿势库与小影协作",
            cover: "/short-drama-styles/cyberpunk-neon.jpg",
            to: "/canvas",
        });
        if (features.ecommerceEnabled) {
            list.push({
                id: "ecommerce",
                tag: "电商视觉 Agent",
                title: "商品卖点 · 多平台成套出图",
                desc: "跨平台风格适配 · 主图精修与详情短片",
                cover: "/short-drama-styles/retro-hong-kong.jpg",
                to: "/ecommerce",
            });
        }
        return list;
    }, [features.ecommerceEnabled, features.shortDramaEnabled]);

    const [slideIndex, setSlideIndex] = useState(0);
    const activeSlide = slides[slideIndex % slides.length] || slides[0];

    useEffect(() => {
        if (studio || reducedMotion || slides.length <= 1) return;
        const timer = window.setInterval(() => {
            setSlideIndex((current) => (current + 1) % slides.length);
        }, 5600);
        return () => window.clearInterval(timer);
    }, [studio, reducedMotion, slides.length]);

    const latestCanvas = recentProjects[0];
    const [recentPopoverOpen, setRecentPopoverOpen] = useState(false);

    const studioTiles = useMemo(() => {
        const tiles: StudioTile[] = [];
        if (features.shortDramaEnabled) {
            tiles.push({
                id: "projects",
                title: "短剧制作",
                subtitle: "精修画布与 3D 导演台",
                cover: "/skill-covers/continuity-board.webp",
                to: "/projects",
            });
        }
        if (features.videoWorkbenchEnabled) {
            tiles.push({
                id: "video-workbench",
                title: "视频工作台",
                subtitle: "首尾帧与参考片段生成",
                cover: "/skill-covers/prompt-timeline.webp",
                to: "/toolbox/video",
            });
        }
        if (features.imageWorkbenchEnabled) {
            tiles.push({
                id: "image-workbench",
                title: "图片工作台",
                subtitle: "预设构图与批量出图",
                cover: "/skill-covers/comparison-sheet.webp",
                to: "/toolbox/image",
            });
        }
        if (features.ecommerceEnabled) {
            tiles.push({
                id: "ecommerce",
                title: "电商 Agent",
                subtitle: "商品卖点与主图套系",
                cover: "/skill-covers/reference-frames.webp",
                to: "/ecommerce",
            });
        }
        tiles.push({
            id: "assets",
            title: "资产库",
            subtitle: "素材管理 · Eagle 与团队共享",
            cover: "/skill-covers/dialogue-tracks.webp",
            to: "/assets",
        });
        if (features.taskCenterEnabled) {
            tiles.push({
                id: "tasks",
                title: "创作历史",
                subtitle: "生成记录与任务队列",
                cover: "/skill-covers/edit-points.webp",
                to: "/tasks",
            });
        }
        return studio ? tiles : tiles.slice(0, 4);
    }, [studio, features.ecommerceEnabled, features.imageWorkbenchEnabled, features.shortDramaEnabled, features.taskCenterEnabled, features.videoWorkbenchEnabled]);

    if (studio) return <StudioTools slides={slides} studioTiles={studioTiles} onStartPrompt={onStartPrompt} onOpenLibrary={onOpenLibrary} canUseSkills={canUseSkills} />;

    const recentPopoverContent = recentProjects.length ? (
        <div className="creation-recent-popover-list">
            <div className="creation-recent-popover-head">
                <span>{t("create.recent.title")}</span>
                <Link to={workspacePath("/canvas")} onClick={() => setRecentPopoverOpen(false)}>
                    {t("create.recent.viewAll")}
                </Link>
            </div>
            {recentProjects.map((project) => (
                <Link key={project.id} to={workspacePath(`/canvas/${project.id}`)} className="creation-recent-popover-item" onPointerEnter={preload} onClick={() => setRecentPopoverOpen(false)}>
                    <span className="creation-recent-popover-thumb">
                        <ProjectPreview project={{ id: project.id, nodes: project.previewNodes }} preferLatestImage />
                    </span>
                    <span className="creation-recent-popover-copy">
                        <strong>{project.title || t("create.recent.untitledCanvas")}</strong>
                        <small>
                            {t("create.recent.nodeCount", { count: project.nodeCount })} · <RelativeTime value={project.updatedAt} />
                        </small>
                    </span>
                </Link>
            ))}
        </div>
    ) : null;

    return (
        <section className="creation-studio-bento" aria-label={t("create.empty.suggestLabel")}>
            {/* Left: Flagship Workflow Carousel */}
            {activeSlide ? (
                <div className="creation-bento-spotlight">
                    <img className="creation-bento-spotlight-bg" src={activeSlide.cover} alt="" aria-hidden="true" />
                    <div className="creation-bento-spotlight-glaze" aria-hidden="true" />
                    <div className="creation-bento-spotlight-copy">
                        <span className="creation-bento-spotlight-tag">{activeSlide.tag}</span>
                        <h3>{activeSlide.title}</h3>
                        <p>{activeSlide.desc}</p>
                    </div>
                    <div className="creation-bento-spotlight-footer">
                        <div className="creation-bento-dots" role="tablist" aria-label="特色工坊切换">
                            {slides.map((slide, index) => (
                                <button
                                    key={slide.id}
                                    type="button"
                                    role="tab"
                                    aria-selected={index === slideIndex % slides.length}
                                    aria-label={slide.tag}
                                    className={index === slideIndex % slides.length ? "is-active" : undefined}
                                    onClick={() => setSlideIndex(index)}
                                />
                            ))}
                        </div>
                        <button type="button" className="creation-bento-spotlight-cta" onClick={() => navigate(workspacePath(activeSlide.to))}>
                            <span>立即进入</span>
                            <ArrowRight aria-hidden="true" />
                        </button>
                    </div>
                </div>
            ) : null}

            {/* Middle: Featured Skills 2x2 */}
            <div className="creation-bento-skills">
                <header className="creation-bento-skills-head">
                    <h3>创作技能</h3>
                    {canUseSkills ? (
                        <Link to={workspacePath("/skills")} className="creation-bento-skills-more">
                            全部技能 &gt;
                        </Link>
                    ) : null}
                </header>
                <div className="creation-bento-skills-grid">
                    {BENTO_SKILLS.map((skill) => (
                        <button key={skill.title} type="button" className="creation-bento-skill-item" onClick={() => onStartPrompt(skill.mode, skill.prompt)}>
                            <img src={skill.cover} alt="" loading="lazy" />
                            <span>{skill.title}</span>
                        </button>
                    ))}
                </div>
            </div>

            {/* Right: 3x2 Studio Matrix (Create Canvas + Recent Canvas + 4 Real Modules) */}
            <div className="creation-bento-matrix">
                <button type="button" className="creation-bento-tile" disabled={!sessionHydrated || !canvasHydrated || creating} onClick={() => void createCanvas()} onPointerEnter={preload} onFocus={preload}>
                    <span className="creation-bento-tile-thumb is-create">
                        <Plus aria-hidden="true" />
                    </span>
                    <span className="creation-bento-tile-copy">
                        <strong>{creating ? t("create.recent.creating") : "新建自由画布"}</strong>
                        <small>{t("create.recent.fromBlank")}</small>
                    </span>
                </button>

                {latestCanvas ? (
                    <Popover
                        open={recentPopoverOpen}
                        onOpenChange={setRecentPopoverOpen}
                        trigger="hover"
                        placement="bottom"
                        arrow={false}
                        classNames={{ root: "creation-control-popover", container: "creation-control-popover-surface", content: "creation-control-popover-content" }}
                        content={recentPopoverContent}
                    >
                        <Link to={workspacePath(`/canvas/${latestCanvas.id}`)} className="creation-bento-tile" onPointerEnter={preload} onFocus={preload} title={latestCanvas.title}>
                            <span className="creation-bento-tile-thumb">
                                <ProjectPreview project={{ id: latestCanvas.id, nodes: latestCanvas.previewNodes }} preferLatestImage />
                            </span>
                            <span className="creation-bento-tile-copy">
                                <strong>{latestCanvas.title || t("create.recent.untitledCanvas")}</strong>
                                <small>
                                    {t("create.recent.nodeCount", { count: latestCanvas.nodeCount })} · <RelativeTime value={latestCanvas.updatedAt} />
                                </small>
                            </span>
                        </Link>
                    </Popover>
                ) : (
                    <button type="button" className="creation-bento-tile" onClick={() => (userId ? navigate(workspacePath("/canvas")) : onRequireLogin?.())} onPointerEnter={preload}>
                        <span className="creation-bento-tile-thumb is-icon">
                            <FolderOpen aria-hidden="true" />
                        </span>
                        <span className="creation-bento-tile-copy">
                            <strong>{t("create.recent.title")}</strong>
                            <small>{userId ? "查看画布库" : "登录后同步云端画布"}</small>
                        </span>
                    </button>
                )}

                {studioTiles.map((tile) => (
                    <Link key={tile.id} to={workspacePath(tile.to)} className="creation-bento-tile">
                        <span className="creation-bento-tile-thumb">
                            <img src={tile.cover} alt="" loading="lazy" />
                        </span>
                        <span className="creation-bento-tile-copy">
                            <strong>{tile.title}</strong>
                            <small>{tile.subtitle}</small>
                        </span>
                    </Link>
                ))}
            </div>
        </section>
    );
}

export function CreationFeaturedWorks({ onStartPrompt }: { onStartPrompt: (mode: CreationMode, prompt: string) => void }) {
    const { t } = useTranslation();
    const [filter, setFilter] = useState<"all" | CreationMode>("all");
    const [limit, setLimit] = useState(12);
    const filtered = curatedInspirations.filter((item) => filter === "all" || item.mode === filter);
    // 只列出真正用到的外部来源；原创条目不写来源声明。
    const declaredSources = Array.from(new Set(curatedInspirations.map((item) => item.sourceId ?? "original")))
        .map((id) => inspirationSources[id])
        .filter((source) => source.notice);
    return (
        <section className="creation-featured-works" aria-labelledby="creation-featured-title">
            <div className="creation-featured-heading">
                <div>
                    <h2 id="creation-featured-title">{t("create.empty.featuredTitle")}</h2>
                </div>
                <p>{t("create.empty.featuredSummary", { count: curatedInspirations.length })}</p>
            </div>
            <div className="creation-inspiration-filters" role="group" aria-label={t("create.empty.filterLabel")}>
                {(["all", "video", "image", "text"] as const).map((value) => (
                    <button
                        key={value}
                        type="button"
                        aria-pressed={filter === value}
                        onClick={() => {
                            setFilter(value);
                            setLimit(12);
                        }}
                    >
                        {value === "all" ? t("create.empty.allInspirations") : modeLabels[value]}
                        <span>{curatedInspirations.filter((item) => value === "all" || item.mode === value).length}</span>
                    </button>
                ))}
            </div>
            <div className="creation-featured-layout">
                {filtered.slice(0, limit).map((item, index) => (
                    <button key={item.title} type="button" className={`product-collection-card creation-featured-card ${index === 0 ? "is-featured-hero" : ""}`} onClick={() => onStartPrompt(item.mode, item.prompt)}>
                        <span className="creation-featured-media">
                            <img src={item.image} alt="" loading="lazy" />
                            <span className="creation-inspiration-overlay">
                                <ArrowUp />
                                {t("create.inspiration.useIdea")}
                            </span>
                        </span>
                        <span className="creation-featured-copy">
                            <strong>{item.title}</strong>
                            <span>{item.description}</span>
                            <em>
                                <Bookmark />
                                {inspirationSourceOf(item).label} · {modeLabels[item.mode]}
                            </em>
                        </span>
                    </button>
                ))}
            </div>
            <footer className="creation-inspiration-footer">
                {limit < filtered.length ? (
                    <Button onClick={() => setLimit((count) => count + 12)}>
                        {t("create.empty.showMore")}
                        <ChevronDown />
                    </Button>
                ) : (
                    <span>{t("create.empty.allShown", { count: filtered.length })}</span>
                )}
                <details>
                    <summary>{t("create.empty.sourcesSummary")}</summary>
                    {declaredSources.map((source) => (
                        <div key={source.name ?? source.label}>
                            <p>{source.notice}</p>
                            {source.repository ? (
                                <a href={source.repository} target="_blank" rel="noreferrer">
                                    {source.name} · {source.license}
                                </a>
                            ) : null}
                        </div>
                    ))}
                </details>
            </footer>
        </section>
    );
}
