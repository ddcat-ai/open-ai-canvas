import { Fragment, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { ArrowLeft, Check, ChevronDown, ChevronLeft } from "lucide-react";
import { CreditStar } from "@/components/ui/credit-star";
import { Popover } from "antd";
import { usePopoverAnchorAlign } from "@/hooks/use-popover-anchor-align";

import { imageQualityLabel } from "@/lib/image-quality";
import { canvasThemes, type CanvasTheme } from "@/lib/canvas-theme";
import { modelCapabilityConfigFor, videoDraftCapabilityFor, videoDurationOptions } from "@/lib/model-capabilities";
import { formatPriceRange, modelQuoteDescription, modelQuoteRequest, normalizeTierResolution, priceTierSummaryLabel, priceTiersForCurrentSelection, tokenPriceRuleDescription } from "@/lib/model-pricing";
import { compatibleModelInGroup, configuredModelDisplayName, modelCompatibilityError, resolveCompatibleModel, type ModelRequirements } from "@/lib/model-selection";
import { groupModelsForPicker, isDirectSystemModel, modelChannelLabel, type ModelPickerGroup } from "@/lib/model-picker-groups";
import { cn } from "@/lib/utils";
import { modelDisplayName, modelIcon, modelOptionName, resolveModelChannel, selectableModelsByCapability, type AiConfig, type ModelCapability } from "@/stores/use-config-store";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { useThemeStore } from "@/stores/use-theme-store";
import { useUserStore } from "@/stores/use-user-store";
import { useModelCatalogStore } from "@/stores/use-model-catalog-store";
import { ModelLogo } from "@/components/model-logo";
import { ModelTags } from "@/components/model-tags";
import { referenceCapabilityTag } from "@/lib/model-tags";
import { quoteModel, type LogicalModelQuote, type PublicChannelModelAvailability } from "@/services/api/logical-models";

type ModelPickerProps = {
    config: AiConfig;
    value?: string;
    onChange: (model: string) => void;
    closeOnSelect?: boolean;
    capability?: ModelCapability;
    className?: string;
    popoverClassName?: string;
    placement?: "topLeft" | "bottomLeft";
    fullWidth?: boolean;
    inline?: boolean;
    mobileBack?: boolean;
    placeholder?: string;
    triggerLabel?: string;
    onOpen?: () => void;
    onMissingConfig?: () => void;
    showSelectedPrice?: boolean;
    showOptionPrices?: boolean;
    variant?: "default" | "creation";
    requirements?: ModelRequirements;
    showConfiguredModelName?: boolean;
    modelFilter?: (model: string) => boolean;
    /** 独立编辑或预览配置不读取当前会话的系统目录状态。 */
    catalogSource?: "session" | "provided";
    /** 调用方额外的不可选原因（例如短剧只能用平台模型）；返回非空串时选项置灰并显示原因。 */
    modelDisabledReason?: (model: string) => string;
    /** 调用方自己算好的选中价格（例如按所选时长分段报价的总积分），替换按模型默认规格的报价。 */
    selectedPrice?: ReactNode;
    /** 拆分触发器文案，供调用方在窄宽度下通过容器查询收纳分组名和渠道标签。 */
    adaptiveTrigger?: boolean;
    /** Use the surrounding user workspace surface when an inline composer is hosted by a spatial shell. */
    workspaceSurface?: boolean;
    /** 仅视频节点使用：插件声明支持 videoDrafts 时的样片→成片模式。 */
    videoDraftMode?: boolean;
    onVideoDraftModeChange?: (enabled: boolean) => void;
};

function videoDraftOptionLabel(modelLabel: string) {
    return `${modelLabel}（样片模式）`;
}

export function ModelPicker({
    config,
    value,
    onChange,
    closeOnSelect = false,
    placement = "bottomLeft",
    capability,
    className,
    popoverClassName,
    fullWidth = false,
    inline = false,
    mobileBack = false,
    placeholder = "选择模型",
    triggerLabel,
    onOpen,
    onMissingConfig,
    showSelectedPrice = true,
    showOptionPrices = showSelectedPrice,
    variant = "creation",
    requirements,
    showConfiguredModelName = false,
    modelFilter,
    catalogSource = "session",
    modelDisabledReason,
    selectedPrice,
    adaptiveTrigger = false,
    workspaceSurface = false,
    videoDraftMode = false,
    onVideoDraftModeChange,
}: ModelPickerProps) {
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const userId = useUserStore((state) => state.user?.id);
    const catalogStatus = useModelCatalogStore((state) => state.status);
    const pickerId = useId();
    // 双保险：即使 store merge 写出非法 theme，这里也兜底到 dark，避免 "reading 'node'" 崩溃
    const rawTheme = useActiveTheme();
    const workspaceTheme = useThemeStore((state) => state.theme);
    const theme = (canvasThemes[(workspaceSurface ? workspaceTheme : rawTheme) as keyof typeof canvasThemes] ?? canvasThemes.dark) as CanvasTheme;
    const [open, setOpen] = useState(false);
    const popoverRef = usePopoverAnchorAlign(open);
    const [availableHeight, setAvailableHeight] = useState(0);
    const menuRef = useRef<HTMLDivElement>(null);
    const triggerRef = useRef<HTMLButtonElement>(null);
    // 画布编辑器里的弹窗要和节点面板同色；其余入口跟随工作台浮层表面。
    const [inSpatialWorkspace, setInSpatialWorkspace] = useState(false);
    useLayoutEffect(() => {
        setInSpatialWorkspace(Boolean(triggerRef.current?.closest(".app-spatial-workspace")));
    }, []);
    const options = useMemo(() => Array.from(new Set(selectableModelsByCapability(config, capability).filter((model) => Boolean(model) && (!modelFilter || modelFilter(model))))), [capability, config, modelFilter]);
    const usesSystemCatalog = catalogSource === "session" && (!config.channels.length || config.channels.some((channel) => channel.scope === "system"));
    const catalogRelevant = usesSystemCatalog && (!options.length || options.some((model) => resolveModelChannel(config, model).scope === "system"));
    const catalogPending = catalogRelevant && Boolean(userId) && catalogStatus !== "ready";
    const catalogMessage = catalogStatus === "loading" ? "正在加载模型…" : catalogStatus === "error" ? (options.length ? "模型列表刷新失败，仍可选择已加载模型。" : "模型列表加载失败，请重试。") : "模型列表尚未加载，请重试。";
    const retryCatalog = () => {
        // 按需加载，避免静态模型展示也初始化整个用户会话模块。
        void import("@/lib/user-session").then(({ refreshSystemChannels }) => refreshSystemChannels()).catch(() => {});
    };
    const getOptionGroups = useMemo(() => {
        let groups: ModelPickerGroup[] | undefined;
        return () => (groups ??= groupModelsForPicker(config, options));
    }, [config, options]);
    const optionGroups = open ? getOptionGroups() : [];
    const storedCurrent = value?.trim() || "";
    const [activeGroupKey, setActiveGroupKey] = useState<string | null>(() => (inline ? (optionGroups.find((group) => group.models.some((item) => item.models.includes(storedCurrent)))?.key ?? null) : null));
    // 参数档位会在选中模型后由调用方归一到其能力配置，不能因为旧模型留下的参数而禁止切换。
    const selectionRequirements = requirements ? { ...requirements, videoSeconds: undefined, imageSize: undefined, options: undefined } : undefined;
    const resolvedCurrent = isDirectSystemModel(config, storedCurrent) ? storedCurrent : resolveCompatibleModel(config, storedCurrent, selectionRequirements) || storedCurrent;
    // 旧画布可能保存过已下架或前端历史内置模型；它们不能重新进入当前可选目录。
    const current = options.includes(resolvedCurrent) ? resolvedCurrent : "";
    const currentPrice = modelMenuPrice(config, current, capability, false, requirements);
    const quoteRequest = useMemo(() => modelQuoteRequest(config, current, capability, requirements), [capability, config, current, requirements]);
    const [routeQuote, setRouteQuote] = useState<LogicalModelQuote | undefined>();
    const creationVariant = variant === "creation";
    const currentChannel = current ? resolveModelChannel(config, current) : undefined;
    const isCurrentCustomChannel = Boolean(current && currentChannel && currentChannel.scope !== "system");
    // 触发器文案拆两段：primary 是模型显示名，secondary 是「· 渠道标签 /（渠道名）」。
    // 仅 adaptiveTrigger 入口使用（其余入口仍走原来的 pickerModelDisplayName/pickerModelOptionLabel 整串）。
    // 各入口的容器查询按所在控件宽度收纳文案。
    const selectedVideoDraft = Boolean(videoDraftMode && current && videoDraftCapabilityFor(config, current));
    const currentLabelParts = adaptiveTrigger && current ? triggerLabelParts(config, current, creationVariant, showConfiguredModelName) : null;

    useLayoutEffect(() => {
        if (!open) return;
        const updateAvailableHeight = () => {
            const { top, bottom } = triggerRef.current!.getBoundingClientRect();
            setAvailableHeight(Math.max(top, window.innerHeight - bottom));
        };
        updateAvailableHeight();
        window.addEventListener("resize", updateAvailableHeight);
        window.addEventListener("scroll", updateAvailableHeight, true);
        return () => {
            window.removeEventListener("resize", updateAvailableHeight);
            window.removeEventListener("scroll", updateAvailableHeight, true);
        };
    }, [open]);

    useEffect(() => {
        if (!userId || !showSelectedPrice || selectedPrice !== undefined || !creditsEnabled || !quoteRequest) {
            setRouteQuote(undefined);
            return;
        }
        const controller = new AbortController();
        setRouteQuote(undefined);
        quoteModel(quoteRequest, controller.signal)
            .then((payload) => setRouteQuote(payload.quote))
            .catch(() => {
                if (!controller.signal.aborted) setRouteQuote(undefined);
            });
        return () => controller.abort();
    }, [creditsEnabled, quoteRequest, selectedPrice !== undefined, showSelectedPrice, userId]);

    useEffect(() => {
        if (inline) return;
        const closeOtherPicker = (event: Event) => {
            if ((event as CustomEvent<string>).detail !== pickerId) setOpen(false);
        };
        window.addEventListener("model-picker-open", closeOtherPicker);
        return () => window.removeEventListener("model-picker-open", closeOtherPicker);
    }, [inline, pickerId]);

    useEffect(() => {
        if (!open) return;
        // 画布拖拽从 pointerdown 开始，须在捕获阶段关闭 Portal 菜单，避免菜单与触发器分离。
        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) return;
            setOpen(false);
        };
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        return () => window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
    }, [open]);

    const setPickerOpen = (nextOpen: boolean) => {
        if (nextOpen && !options.length && !catalogPending) onMissingConfig?.();
        if (nextOpen) window.dispatchEvent(new CustomEvent("model-picker-open", { detail: pickerId }));
        if (nextOpen) {
            onOpen?.();
            const optionGroups = getOptionGroups();
            setActiveGroupKey(optionGroups.find((group) => group.models.some((item) => item.models.includes(current)))?.key ?? null);
        }
        setOpen(nextOpen);
    };
    const focusMenuOption = (last = false) => {
        window.requestAnimationFrame(() => {
            const buttons = visiblePickerOptions(menuRef.current);
            focusPickerOption(last ? buttons.at(-1) : buttons[0]);
        });
    };
    const handleTriggerKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
        if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
        event.preventDefault();
        setPickerOpen(true);
        focusMenuOption(event.key === "ArrowUp");
    };
    const showModelGroups = () => {
        setActiveGroupKey(null);
        focusMenuOption();
    };
    const handleMenuKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if (event.key === "Escape" && !inline) {
            event.preventDefault();
            setOpen(false);
            triggerRef.current?.focus({ preventScroll: true });
            return;
        }
        if (event.key === "ArrowLeft" && activeGroupKey !== null) {
            event.preventDefault();
            showModelGroups();
            return;
        }
        if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
        const buttons = visiblePickerOptions(event.currentTarget);
        if (!buttons.length) return;
        event.preventDefault();
        const activeIndex = buttons.indexOf(document.activeElement as HTMLButtonElement);
        const nextIndex = event.key === "Home" ? 0 : event.key === "End" ? buttons.length - 1 : event.key === "ArrowUp" ? Math.max(0, activeIndex - 1) : Math.min(buttons.length - 1, activeIndex + 1);
        focusPickerOption(buttons[nextIndex]);
    };
    const renderMenu = () => (
        <div
            ref={menuRef}
            data-canvas-no-zoom
            className={cn("canvas-model-picker-menu creation-model-picker-menu max-w-[calc(100vw-24px)]", activeGroupKey === null ? "is-brand-list" : "is-model-list", inline && "is-inline")}
            style={inline ? undefined : ({ "--canvas-model-picker-available-height": `${availableHeight}px` } as CSSProperties)}
            role="listbox"
            aria-label={placeholder}
            onKeyDown={handleMenuKeyDown}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            {options.length > 0 && catalogPending ? (
                <div className="canvas-model-picker-status" role="status">
                    <span>{catalogMessage}</span>
                    {catalogStatus !== "loading" ? (
                        <button type="button" onClick={retryCatalog}>
                            重新加载
                        </button>
                    ) : null}
                </div>
            ) : null}
            {optionGroups.length ? (
                activeGroupKey === null ? (
                    <div className="canvas-model-picker-brands" aria-label="选择产品模型">
                        {optionGroups.map((group) => {
                            const groupCurrent = group.models.find((item) => item.models.includes(current));
                            return (
                                <button
                                    key={group.key}
                                    type="button"
                                    data-model-picker-item
                                    className={cn("canvas-model-picker-brand", groupCurrent && "is-active")}
                                    aria-pressed={Boolean(groupCurrent)}
                                    onClick={() => {
                                        setActiveGroupKey(group.key);
                                        focusMenuOption();
                                    }}
                                >
                                    <span className="canvas-model-picker-brand-icon">
                                        <ModelLogo icon={group.icon} size={22} />
                                    </span>
                                    <span className="canvas-model-picker-brand-copy">
                                        <span className="flex items-center gap-2 min-w-0">
                                            <strong className="truncate">{group.label}</strong>
                                            {group.scope === "我的模型" ? (
                                                <span className="shrink-0 rounded px-2 py-0.5 text-[var(--fs-label)] font-medium leading-none bg-blue-500/10 text-blue-600 dark:text-blue-400 border border-blue-500/25">个人渠道</span>
                                            ) : null}
                                        </span>
                                        <small className="canvas-model-picker-brand-meta">
                                            <span className="canvas-model-picker-brand-subtext">
                                                {group.models.length} 个{group.kind === "product" ? "渠道" : "模型"}
                                                {group.scope ? ` · ${group.scope}` : ""}
                                            </span>
                                            <ModelRecentHealthTrack availability={groupAvailability(config, group)} />
                                        </small>
                                    </span>
                                    <ChevronDown className="canvas-model-picker-brand-arrow" aria-hidden="true" />
                                </button>
                            );
                        })}
                    </div>
                ) : (
                    <div className="canvas-model-picker-two-pane">
                        {inline || (mobileBack && optionGroups.length > 1) ? (
                            <button
                                type="button"
                                className={cn("canvas-model-picker-back", !inline && "canvas-model-picker-mobile-back")}
                                data-model-picker-item
                                onClick={() => {
                                    setActiveGroupKey(null);
                                    focusMenuOption();
                                }}
                            >
                                <ArrowLeft size={14} aria-hidden="true" /> 全部模型
                            </button>
                        ) : null}
                        {!inline ? (
                            <div className="canvas-model-picker-brand-rail" aria-label="产品模型">
                                {optionGroups.map((group) => {
                                    return (
                                        <button
                                            key={group.key}
                                            type="button"
                                            className={cn("canvas-model-picker-brand", activeGroupKey === group.key && "is-active")}
                                            aria-pressed={activeGroupKey === group.key}
                                            onClick={() => setActiveGroupKey(group.key)}
                                        >
                                            <span className="canvas-model-picker-brand-icon">
                                                <ModelLogo icon={group.icon} size={22} />
                                            </span>
                                            <span className="canvas-model-picker-brand-copy">
                                                <span className="flex items-center gap-2 min-w-0">
                                                    <strong className="truncate">{group.label}</strong>
                                                    {group.scope === "我的模型" ? (
                                                        <span className="shrink-0 rounded px-2 py-0.5 text-[var(--fs-label)] font-medium leading-none bg-blue-500/10 text-blue-600 dark:text-blue-400 border border-blue-500/25">个人渠道</span>
                                                    ) : null}
                                                </span>
                                                <small className="canvas-model-picker-brand-meta">
                                                    <span className="canvas-model-picker-brand-subtext">
                                                        {group.models.length} 个{group.kind === "product" ? "渠道" : "模型"}
                                                        {group.scope ? ` · ${group.scope}` : ""}
                                                    </span>
                                                    <ModelRecentHealthTrack availability={groupAvailability(config, group)} />
                                                </small>
                                            </span>
                                            <ChevronDown className="canvas-model-picker-brand-arrow" aria-hidden="true" />
                                        </button>
                                    );
                                })}
                            </div>
                        ) : null}
                        {optionGroups
                            .filter((group) => group.key === activeGroupKey)
                            .map((group) => (
                                <section key={group.key} className="canvas-model-picker-group canvas-model-picker-model-pane min-w-0">
                                    {/* 已有生产「全部模型」返回按钮时不再重复显示窄屏返回。 */}
                                    {!inline && !(mobileBack && optionGroups.length > 1) ? (
                                        <button type="button" className="canvas-model-picker-return" onClick={showModelGroups}>
                                            <ChevronLeft aria-hidden="true" />
                                            返回模型列表
                                        </button>
                                    ) : null}
                                    <div className="grid min-w-0 gap-1">
                                        {group.models.map((modelGroup) => {
                                            const selected = modelGroup.models.includes(current);
                                            const usable = modelDisabledReason ? modelGroup.models.filter((item) => !modelDisabledReason(item)) : modelGroup.models;
                                            const model = usable.length ? compatibleModelInGroup(config, usable, selectionRequirements, selected ? current : undefined) : undefined;
                                            const displayModel = model || (selected ? current : modelGroup.models[0]);
                                            const disabledReason = model
                                                ? ""
                                                : usable.length
                                                  ? modelCompatibilityError(config, usable[0], selectionRequirements) || "当前输入不符合该模型能力"
                                                  : modelDisabledReason?.(modelGroup.models[0]) || "该模型不可用";
                                            const baseOptionLabel = group.kind === "product" ? modelGroup.label : undefined;
                                            const regularSelected = selected && !selectedVideoDraft;
                                            const regularOption = (
                                                <button
                                                    key={modelGroup.key}
                                                    type="button"
                                                    data-model-picker-item
                                                    role="option"
                                                    aria-selected={regularSelected}
                                                    aria-disabled={Boolean(disabledReason)}
                                                    disabled={Boolean(disabledReason)}
                                                    className="canvas-model-picker-option disabled:cursor-not-allowed disabled:opacity-45"
                                                    style={{ background: regularSelected ? theme.toolbar.activeBg : "transparent", color: theme.node.text }}
                                                    onClick={() => {
                                                        if (!model) return;
                                                        if (inline) {
                                                            onChange(model);
                                                            return;
                                                        }
                                                        if (closeOnSelect) {
                                                            setOpen(false);
                                                            triggerRef.current?.focus({ preventScroll: true });
                                                        }
                                                        onChange(model);
                                                        onVideoDraftModeChange?.(false);
                                                        setOpen(false);
                                                        window.requestAnimationFrame(() => triggerRef.current?.focus());
                                                    }}
                                                >
                                                    <ModelLabel
                                                        config={config}
                                                        model={displayModel}
                                                        capability={capability}
                                                        theme={theme}
                                                        creationVariant
                                                        showConfiguredModelName={showConfiguredModelName}
                                                        label={baseOptionLabel}
                                                        requirements={requirements}
                                                        showPrice={showOptionPrices && creditsEnabled}
                                                        disabledReason={disabledReason}
                                                        showDescription
                                                    />
                                                    <span className="canvas-model-picker-option-check ml-1 shrink-0" aria-hidden="true">
                                                        {regularSelected ? <Check className="size-full" style={{ color: theme.node.activeStroke }} /> : null}
                                                    </span>
                                                </button>
                                            );
                                            const draftCapability = capability === "video" && model && onVideoDraftModeChange ? videoDraftCapabilityFor(config, displayModel) : undefined;
                                            if (!draftCapability || !onVideoDraftModeChange) return regularOption;
                                            const draftSelected = selected && selectedVideoDraft;
                                            return (
                                                <Fragment key={`${modelGroup.key}:draft`}>
                                                    {regularOption}
                                                    <button
                                                        type="button"
                                                        data-model-picker-item
                                                        role="option"
                                                        aria-selected={draftSelected}
                                                        aria-disabled={Boolean(disabledReason)}
                                                        disabled={Boolean(disabledReason)}
                                                        className="canvas-model-picker-option disabled:cursor-not-allowed disabled:opacity-45"
                                                        style={{ background: draftSelected ? theme.toolbar.activeBg : "transparent", color: theme.node.text }}
                                                        onClick={() => {
                                                            if (!model) return;
                                                            onChange(model);
                                                            onVideoDraftModeChange(true);
                                                            setOpen(false);
                                                            window.requestAnimationFrame(() => triggerRef.current?.focus());
                                                        }}
                                                    >
                                                        <ModelLabel
                                                            config={{ ...config, vquality: draftCapability.resolution, videoDraftMode: true }}
                                                            model={displayModel}
                                                            capability={capability}
                                                            theme={theme}
                                                            creationVariant
                                                            showConfiguredModelName={showConfiguredModelName}
                                                            label={videoDraftOptionLabel(baseOptionLabel ?? pickerModelDisplayName(config, displayModel, showConfiguredModelName))}
                                                            requirements={requirements}
                                                            showPrice={showOptionPrices && creditsEnabled}
                                                            disabledReason={disabledReason}
                                                            showDescription
                                                        />
                                                        <span className="canvas-model-picker-option-check ml-1 shrink-0" aria-hidden="true">
                                                            {draftSelected ? <Check className="size-full" style={{ color: theme.node.activeStroke }} /> : null}
                                                        </span>
                                                    </button>
                                                </Fragment>
                                            );
                                        })}
                                    </div>
                                </section>
                            ))}
                    </div>
                )
            ) : (
                <div className="canvas-model-picker-empty" style={{ color: theme.node.muted }}>
                    <span role={catalogPending ? "status" : undefined}>{catalogPending ? catalogMessage : emptyModelLabel(config, capability)}</span>
                    {catalogPending && catalogStatus !== "loading" ? (
                        <button type="button" className="canvas-model-picker-recovery" onClick={retryCatalog}>
                            重新加载
                        </button>
                    ) : null}
                </div>
            )}
        </div>
    );

    if (inline) return renderMenu();

    return (
        <div className={cn(fullWidth ? "w-full min-w-0" : "w-fit max-w-full")} onMouseDown={(event) => event.stopPropagation()} onPointerDown={(event) => event.stopPropagation()}>
            <Popover
                ref={popoverRef}
                open={open}
                onOpenChange={setPickerOpen}
                trigger="click"
                placement={placement}
                align={{ overflow: { adjustY: true, shiftX: true } }}
                arrow={false}
                motion={{ motionName: "" }}
                destroyOnHidden
                content={open ? renderMenu() : <></>}
                classNames={{
                    root: cn("canvas-model-picker-popover", "creation-model-picker-popover", popoverClassName),
                    container: cn("canvas-composer-popover-surface", "creation-model-picker-surface"),
                    content: "canvas-composer-popover-content",
                }}
                // 弹窗与发起它的输入框同一表面：画布入口取节点面板色，工作台入口回退到 --user-surface-raised（model-picker.css）。
                styles={{
                    container: (!inSpatialWorkspace || workspaceSurface
                        ? {}
                        : {
                              "--model-picker-surface": theme.node.panel,
                              "--model-picker-ink": theme.node.text,
                              "--model-picker-edge": theme.toolbar.border,
                          }) as CSSProperties,
                }}
            >
                <button
                    ref={triggerRef}
                    type="button"
                    className={cn("canvas-composer-model-picker", fullWidth ? "w-full" : "min-w-36 max-w-full", className)}
                    aria-haspopup="listbox"
                    aria-expanded={open}
                    aria-label={placeholder}
                    title={current ? pickerModelOptionLabel(config, current, showConfiguredModelName) : placeholder}
                    onKeyDown={handleTriggerKeyDown}
                >
                    <span className="canvas-model-picker-label flex min-w-0 items-center gap-2">
                        <span className="canvas-model-picker-trigger-icon">
                            <ModelIcon config={config} model={current} />
                        </span>
                        <span className="canvas-model-picker-trigger-text min-w-0 flex-1 truncate">
                            {triggerLabel ||
                                (current ? (
                                    adaptiveTrigger && currentLabelParts ? (
                                        <>
                                            <span className="canvas-model-picker-trigger-primary">{selectedVideoDraft ? videoDraftOptionLabel(currentLabelParts.primary) : currentLabelParts.primary}</span>
                                            {currentLabelParts.secondary ? <span className="canvas-model-picker-trigger-secondary">{` · ${currentLabelParts.secondary}`}</span> : null}
                                        </>
                                    ) : creationVariant ? (
                                        pickerModelDisplayName(config, current, showConfiguredModelName)
                                    ) : (
                                        pickerModelOptionLabel(config, current, showConfiguredModelName)
                                    )
                                ) : (
                                    placeholder
                                ))}
                        </span>
                        {isCurrentCustomChannel ? <span className="shrink-0 rounded px-2 py-0.5 text-[var(--fs-label)] font-medium leading-none bg-blue-500/10 text-blue-600 dark:text-blue-400 border border-blue-500/25">个人</span> : null}
                        {selectedPrice !== undefined ? selectedPrice : showSelectedPrice && creditsEnabled ? <ModelPrice price={currentPrice} quote={routeQuote} compact /> : null}
                    </span>
                    <ChevronDown className={cn("canvas-model-picker-chevron", open && "is-open")} aria-hidden="true" />
                </button>
            </Popover>
        </div>
    );
}

function visiblePickerOptions(menu: HTMLDivElement | null) {
    return Array.from(menu?.querySelectorAll<HTMLButtonElement>("[data-model-picker-item]:not(:disabled)") ?? []).filter((button) => button.getClientRects().length > 0);
}

function focusPickerOption(target: HTMLButtonElement | null | undefined) {
    if (!target) return;
    target.focus({ preventScroll: true });
    // Only reveal the focused row inside its pane; scrolling portal ancestors moves the page.
    const pane = target.closest<HTMLElement>(".canvas-model-picker-model-pane, .canvas-model-picker-menu");
    if (!pane) return;
    const row = target.getBoundingClientRect();
    const top = pane.getBoundingClientRect().top + pane.clientTop;
    const bottom = top + pane.clientHeight;
    const delta = row.top < top ? row.top - top : row.bottom > bottom ? row.bottom - bottom : 0;
    if (delta) pane.scrollTop += delta;
}

function emptyModelLabel(config: AiConfig, capability?: ModelCapability) {
    const label = capability === "image" ? "生图" : capability === "video" ? "视频" : capability === "text" ? "文本" : capability === "audio" ? "音频" : "";
    if (capability && config.models.length) return `暂无支持当前输入的${label}模型`;
    return config.models.length ? `暂无匹配的${label}模型` : "当前没有可用模型，请联系管理员或检查模型配置";
}

export function ModelLabel({
    config,
    model,
    capability,
    theme,
    creationVariant,
    showConfiguredModelName,
    label,
    requirements,
    showPrice,
    disabledReason,
    showDescription,
}: {
    config: AiConfig;
    model: string;
    capability?: ModelCapability;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    creationVariant: boolean;
    showConfiguredModelName: boolean;
    label?: string;
    requirements?: ModelRequirements;
    showPrice: boolean;
    disabledReason?: string;
    showDescription: boolean;
}) {
    const meta = modelMenuMeta(model, capability);
    const channel = resolveModelChannel(config, model);
    const logicalCost = channel.modelCosts?.find((item) => item.model === modelOptionName(model));
    const logicalSpec = logicalCost?.logicalCapabilitySpec;
    const videoProfile = capability === "video" ? modelCapabilityConfigFor(config, model).video : undefined;
    const videoSummary = videoProfile ? [videoProfile.durationSupported === false ? "" : formatDurationSummary(videoProfile), videoProfile.resolutions.map((item) => item.toUpperCase()).join("/")].filter(Boolean).join(" · ") : "";
    // 文本模型同样标出能识别几张图、几个视频；未开启识图 / 视频识别时上限为 0，不出标签。
    const textReferences = capability === "text" ? modelCapabilityConfigFor(config, model).text?.references : undefined;
    const capabilityTag = referenceCapabilityTag(videoProfile?.references ?? textReferences);
    const modelTags = capabilityTag ? [capabilityTag, ...(logicalCost?.tags || [])] : logicalCost?.tags;
    const capabilitySummary = disabledReason || logicalCost?.description?.trim() || (isDirectSystemModel(config, model) ? "" : logicalSpec ? logicalCapabilitySummary(logicalSpec) : videoProfile ? videoSummary : meta.description);
    return (
        <span className="flex w-full min-w-0 items-center gap-2 overflow-hidden py-0">
            <span className="canvas-model-picker-option-logo grid size-6 shrink-0 place-items-center">
                <ModelIcon config={config} model={model} />
            </span>
            <span className="min-w-0 flex-1 overflow-hidden">
                <span className="canvas-model-picker-option-heading">
                    <span className="canvas-model-picker-option-title flex min-w-0 items-center gap-2 overflow-hidden">
                        <span className="canvas-model-picker-option-name text-[var(--fs-label)] font-medium leading-none truncate !flex-initial max-w-full" title={label || pickerModelDisplayName(config, model, showConfiguredModelName)}>
                            {label || pickerModelDisplayName(config, model, showConfiguredModelName)}
                        </span>
                        {channel.scope !== "system" ? <span className="shrink-0 rounded px-2 py-0.5 text-[var(--fs-label)] font-medium leading-none bg-blue-500/10 text-blue-600 dark:text-blue-400 border border-blue-500/25">个人</span> : null}
                        {showPrice ? (
                            <span className="canvas-model-picker-option-price">
                                {/* 候选模型展示自身价目；当前参数的精确报价只在选中后的触发器显示。 */}
                                <ModelPrice price={modelMenuPrice(config, model, capability, true, requirements)} />
                            </span>
                        ) : null}
                    </span>
                    <ModelAvailabilityBadge availability={modelAvailability(config, model)} available={logicalCost?.available ?? true} showAvailability={channel.scope === "system"} />
                </span>
                <span className={cn("canvas-model-picker-description mt-1 block", showDescription && "is-visible")} style={{ color: theme.node.muted }}>
                    {capabilitySummary}
                </span>
                <ModelTags tags={modelTags} />
            </span>
            {!creationVariant && meta.time ? (
                <span className="shrink-0 rounded-full px-2 py-0.5 text-[var(--fs-tiny)] tabular-nums" style={{ background: theme.toolbar.itemHover, color: theme.node.muted }}>
                    {meta.time}
                </span>
            ) : null}
        </span>
    );
}

function logicalCapabilitySummary(spec: NonNullable<NonNullable<AiConfig["channels"][number]["modelCosts"]>[number]["logicalCapabilitySpec"]>) {
    const operationLabels: Record<string, string> = {
        text_to_video: "文生视频",
        image_to_video: "图生视频",
        reference_to_video: "全模态参考",
        audio_to_video: "音频生视频",
        extend: "视频续写",
        inpaint: "局部修改",
        replace_element: "元素替换",
        camera_motion: "运镜调整",
        style_transfer: "风格迁移",
    };
    const inputLabels: Record<string, { label: string; unit: string }> = {
        image: { label: spec.capability === "text" ? "图片理解" : "参考图片", unit: "张" },
        video: { label: spec.capability === "text" ? "视频理解" : "参考视频", unit: "个" },
        audio: { label: "参考音频", unit: "个" },
        mask: { label: "蒙版", unit: "张" },
    };
    const optionLabels: Record<string, string> = {
        size: "画面比例",
        aspectRatio: "画面比例",
        quality: "生成质量",
        count: "输出数量",
        videoSeconds: "视频时长",
        duration: "视频时长",
        vquality: "输出分辨率",
        resolution: "输出分辨率",
        audioVoice: "音色",
        audioFormat: "音频格式",
        audioSpeed: "语速",
    };
    const values: string[] = [];
    values.push(...(spec.operations || []).map((operation) => operationLabels[operation] || operation));
    for (const [name, constraint] of Object.entries(spec.inputs || {})) {
        if (constraint.max <= 0) continue;
        const definition = inputLabels[name];
        if (!definition) continue;
        values.push(spec.capability === "text" ? `支持${definition.label}` : `${definition.label}最多 ${constraint.max}${definition.unit}`);
    }
    for (const [name, constraint] of Object.entries(spec.options || {})) {
        const label = optionLabels[name];
        if (!label) continue;
        if (constraint.values?.length) values.push(`${label} ${constraint.values.map(publicScalarLabel).join("/")}`);
        else if (constraint.min !== undefined && constraint.max !== undefined) values.push(`${label} ${constraint.min}-${constraint.max}`);
    }
    return values.slice(0, 2).join(" · ") || "智能匹配当前输入";
}

function publicScalarLabel(value: unknown) {
    if (value === true) return "支持";
    if (value === false) return "关闭";
    return String(value);
}

function formatDurationSummary(profile: NonNullable<ReturnType<typeof modelCapabilityConfigFor>["video"]>) {
    const values = videoDurationOptions(profile);
    if (profile.duration.selection === "enum") return values.map((item) => `${item}s`).join("/");
    return `${profile.duration.min || values[0]}-${profile.duration.max || values[values.length - 1]}s`;
}

type ModelMenuPrice = { kind: "tiers"; label: string; compactLabel: string; title: string } | { kind: "estimate"; label?: string; title?: string } | { kind: "fixed"; value: number; unit: "次" | "秒" };

function modelMenuPrice(config: AiConfig, model: string, capability?: ModelCapability, summary = false, requirements?: ModelRequirements): ModelMenuPrice | null | undefined {
    if (!model) return undefined;
    const channel = resolveModelChannel(config, model);
    const cost = channel.modelCosts?.find((item) => item.model === modelOptionName(model));
    if (!cost) return channel.scope === "system" ? null : undefined;
    if (cost.pricePolicy === "channel") {
        const tiers = cost.logicalPriceTiers || [];
        if (!tiers.length) return null;
        const matched = summary ? tiers : priceTiersForCurrentSelection(tiers, capability, config, requirements);
        if (!summary && !matched.length) return { kind: "tiers", label: "当前规格无报价", compactLabel: "当前规格无报价", title: "请调整参数，或选择支持当前规格的渠道" };
        return channelTierPriceSummary(matched.length ? matched : tiers, tiers, capability);
    }
    if (cost.billingMode === "token") {
        const rate = cost.outputTokenPriceMicrocredits;
        return capability === "video" && typeof rate === "number" && Number.isFinite(rate) && rate >= 0
            ? { kind: "estimate", label: formatPriceRange([rate / 1_000_000], "/M Token"), title: `${formatPriceRange([rate / 1_000_000], "积分/百万视频 Token")}；按视频 Token 单价预估，优先按有效上游用量结算；未返回用量时按视频公式结算` }
            : { kind: "estimate" };
    }
    return { kind: "fixed", value: cost.unitPriceMicrocredits / 1_000_000, unit: cost.billingMode === "per_second" ? "秒" : "次" };
}

export function pickerModelDisplayName(config: AiConfig, model: string, showConfiguredModelName = false) {
    const name = showConfiguredModelName ? configuredModelDisplayName(config, model) : modelDisplayName(config, model);
    return isDirectSystemModel(config, model) ? `${name} · ${modelChannelLabel(config, model)}` : name;
}

function pickerModelOptionLabel(config: AiConfig, model: string, showConfiguredModelName: boolean) {
    const displayName = showConfiguredModelName ? configuredModelDisplayName(config, model) : modelDisplayName(config, model);
    const channel = resolveModelChannel(config, model);
    return channel.scope === "system" ? pickerModelDisplayName(config, model, showConfiguredModelName) : `${displayName}（${channel.name}）`;
}

// 触发器文案两段拆分，与 pickerModelDisplayName / pickerModelOptionLabel 一一对应（default 变体
// 直连系统模型也要带「· 渠道标签」，渠道模型带「（渠道名）」），仅把次要段拆进独立 span。
// 展示名与模型名相同（未设置展示名）时省去第二段，避免「x · x」重复。
function triggerLabelParts(config: AiConfig, model: string, creationVariant: boolean, showConfiguredModelName: boolean): { primary: string; secondary: string } {
    const displayName = showConfiguredModelName ? configuredModelDisplayName(config, model) : modelDisplayName(config, model);
    let secondary = "";
    if (isDirectSystemModel(config, model)) {
        secondary = modelChannelLabel(config, model);
    } else if (!creationVariant) {
        const channel = resolveModelChannel(config, model);
        if (channel.scope !== "system") secondary = `（${channel.name}）`;
    }
    return { primary: displayName, secondary: secondary && secondary !== displayName ? secondary : "" };
}

function channelTierPriceSummary(
    visibleTiers: NonNullable<NonNullable<AiConfig["channels"][number]["modelCosts"]>[number]["logicalPriceTiers"]>,
    allTiers: NonNullable<NonNullable<AiConfig["channels"][number]["modelCosts"]>[number]["logicalPriceTiers"]>,
    capability?: ModelCapability,
): Extract<ModelMenuPrice, { kind: "tiers" }> {
    const label = priceTierSummaryLabel(visibleTiers, capability, true);
    const ruleNotes = allTiers.flatMap((tier) => tier.tokenPriceRules || []).map(tokenPriceRuleDescription);
    return {
        kind: "tiers",
        label,
        compactLabel: label,
        title: `系统规格价格：${allTiers.map((tier) => `${tierSpecificationLabel(tier)} ${priceTierSummaryLabel([tier], capability)}`).join("；")}${allTiers.some((tier) => tier.billingMode === "token") ? (capability === "video" ? "；优先按有效上游用量结算，未返回用量时按视频公式结算" : "；Token 费用为预估，最终按成功任务的实际用量结算") : ""}${ruleNotes.length ? `。分时与上下文价格（上海时间，任务创建时锁定时段，按实际输入 Token 选档，未命中按上述基础价）：${ruleNotes.join("；")}` : ""}`,
    };
}

function tierResolutionLabel(value: string) {
    const normalized = normalizeTierResolution(value);
    return normalized === "*" ? "全部分辨率" : normalized.toUpperCase();
}

function tierDurationLabel(seconds: number) {
    return seconds > 0 ? `${seconds} 秒` : "全部时长";
}

function tierSpecificationLabel(tier: NonNullable<NonNullable<AiConfig["channels"][number]["modelCosts"]>[number]["logicalPriceTiers"]>[number]) {
    const selector = tier.selector || {};
    const operationLabels: Record<string, string> = {
        text_to_image: "文生图",
        image_to_image: "图生图",
        layered_generation: "分层生成",
        layer_decomposition: "拆分已有图",
        text_to_video: "文生视频",
        image_to_video: "图生视频",
        video_to_video: "视频生视频",
    };
    const operation = selector.operation && selector.operation !== "*" ? operationLabels[selector.operation] || selector.operation : "";
    const details = [
        operation,
        selector.quality && selector.quality !== "*" ? imageQualityLabel(selector.quality) : "",
        selector.resolution && selector.resolution !== "*" ? imageQualityLabel(selector.resolution) : "",
        selector.size && selector.size !== "*" ? selector.size : "",
        tier.resolution !== "*" ? tierResolutionLabel(tier.resolution) : "",
        tier.videoSeconds ? tierDurationLabel(tier.videoSeconds) : "",
        selector.imageCount && selector.imageCount !== "*" ? `${selector.imageCount} 张参考图` : "",
        selector.videoGenerateAudio === "true" ? "有声" : selector.videoGenerateAudio === "false" ? "无声" : "",
    ].filter(Boolean);
    return details.length ? details.join(" / ") : "默认规格";
}

function ModelPrice({ price, quote, compact = false }: { price: ModelMenuPrice | null | undefined; quote?: LogicalModelQuote; compact?: boolean }) {
    if (quote) {
        const amount = (quote.amountMicrocredits / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
        const label = quote.estimated ? `预估:${amount}` : `${amount}`;
        return (
            <span className="model-picker-price inline-flex shrink-0 items-center gap-1 text-[var(--fs-tiny)] font-semibold tabular-nums" aria-label={modelQuoteDescription(quote)}>
                <CreditStar className="model-picker-price-icon" aria-hidden="true" />
                {compact ? label : `${label} 积分`}
            </span>
        );
    }
    if (price === undefined) return null;
    if (price === null) return compact ? null : <span className="shrink-0 text-[var(--fs-tiny)] text-foreground/40">未配置</span>;
    if (price.kind === "tiers") {
        return (
            <span className="model-picker-price inline-flex shrink-0 items-center gap-1 text-[var(--fs-tiny)] font-semibold tabular-nums" title={price.title} aria-label={price.title}>
                <CreditStar className="model-picker-price-icon" aria-hidden="true" />
                {compact ? price.compactLabel : price.label}
            </span>
        );
    }
    if (price.kind === "estimate") {
        return (
            <span className="model-picker-price inline-flex shrink-0 items-center text-[var(--fs-tiny)] font-semibold" title={price.title} aria-label={price.title}>
                <CreditStar className="model-picker-price-icon" aria-hidden="true" />
                {price.label || "按量预估"}
            </span>
        );
    }
    return (
        <span className="model-picker-price inline-flex shrink-0 items-center gap-1 text-[var(--fs-tiny)] font-semibold tabular-nums">
            <CreditStar className="model-picker-price-icon" aria-hidden="true" />
            {price.value.toLocaleString("zh-CN", { maximumFractionDigits: compact ? 3 : 6 })}
            {compact ? "/" : " 积分/"}
            {price.unit}
        </span>
    );
}

function modelAvailability(config: AiConfig, model: string): PublicChannelModelAvailability | undefined {
    if (!model) return undefined;
    const channel = resolveModelChannel(config, model);
    return channel.modelCosts?.find((item) => item.model === modelOptionName(model))?.availability;
}

function groupAvailability(config: AiConfig, group: ModelPickerGroup): PublicChannelModelAvailability | undefined {
    for (const mg of group.models) {
        for (const m of mg.models) {
            const avail = modelAvailability(config, m);
            if (avail) return avail;
        }
    }
    return undefined;
}

export function ModelRecentHealthTrack({ availability, inPopover = false }: { availability?: PublicChannelModelAvailability; inPopover?: boolean }) {
    const recentResults = availability?.recentResults ?? [];
    const successCount = recentResults.filter(Boolean).length;
    const failCount = recentResults.filter((item) => item === false).length;
    const hasRuns = recentResults.length > 0;
    const title = hasRuns ? `最近 ${recentResults.length} 次调用：${successCount} 成功，${failCount} 失败` : "近期暂无调用记录";

    return (
        <span className={cn("model-picker-availability-track", inPopover && "in-popover")} title={title} aria-label={title}>
            {Array.from({ length: 10 }).map((_, idx) => {
                const hasRun = idx < recentResults.length;
                const isSuccess = hasRun ? recentResults[idx] : null;
                const stateClass = isSuccess === true ? "is-success" : isSuccess === false ? "is-failed" : "is-empty";
                return (
                    <span key={idx} className={cn("model-picker-availability-pill", inPopover && "in-popover", stateClass)} title={inPopover ? (hasRun ? `第 ${idx + 1} 次：${isSuccess ? "成功" : "失败"}` : `槽位 ${idx + 1}：未发生调用`) : undefined} />
                );
            })}
        </span>
    );
}

function ModelAvailabilityBadge({ availability, available, showAvailability }: { availability?: PublicChannelModelAvailability; available: boolean; showAvailability: boolean }) {
    const [open, setOpen] = useState(false);
    const popoverRef = usePopoverAnchorAlign(open);
    if (!showAvailability) return null;
    const recentResults = availability?.recentResults ?? [];
    const successCount = recentResults.filter(Boolean).length;
    const failCount = recentResults.filter((item) => item === false).length;
    const hasRuns = recentResults.length > 0;

    const label = availability?.dataState === "ready" && availability.rate24h !== null ? `${Math.round(availability.rate24h * 100)}%` : availability?.dataState === "insufficient" ? "数据不足" : "暂无数据";
    const trend = availability?.trend7d || [];
    const trendSamples = trend.reduce((total, item) => total + item.sampleCount, 0);
    const summary = hasRuns
        ? `最近${recentResults.length}次调用：${successCount}成功、${failCount}失败；当前${available ? "可用" : "不可用"}`
        : availability
          ? `当前${available ? "可用" : "不可用"}；近24小时${label}，暂无近期调用记录`
          : `当前${available ? "可用" : "不可用"}；历史成功率暂不可用`;

    const content = availability ? (
        <div className="model-picker-availability-popover">
            <div className="model-picker-availability-popover-head">
                <strong>最近 10 次调用</strong>
                <span className={failCount > 0 ? "has-failures" : ""}>{hasRuns ? `${successCount} 成功 / ${failCount} 失败` : "暂无调用记录"}</span>
            </div>
            <div className="model-picker-availability-popover-meta">{hasRuns ? `共记录最近 ${recentResults.length} 次执行（绿=成功 红=失败 灰=无记录）` : "该模型近期尚无调用记录，默认展示10个空槽"}</div>
            <div style={{ margin: "6px 0 8px" }}>
                <ModelRecentHealthTrack availability={availability} inPopover />
            </div>
            <div className="model-picker-availability-popover-head" style={{ marginTop: 8 }}>
                <strong>近24小时成功率</strong>
                <span>{label}</span>
            </div>
            <div className="model-picker-availability-popover-meta">
                {availability.sampleCount24h} 次 create 尝试 · 7天样本 {trendSamples} 条
            </div>
            <div className="model-picker-availability-trend" aria-label="近7天成功率趋势">
                {trend.map((item) => {
                    const dayLabel = item.rate === null ? "暂无数据" : `${Math.round(item.rate * 100)}%`;
                    return (
                        <span key={item.day} className={`model-picker-availability-segment is-${item.dataState}`} title={`${item.day}：${dayLabel}，${item.sampleCount} 条`} style={item.rate === null ? undefined : { opacity: 0.35 + item.rate * 0.65 }} />
                    );
                })}
            </div>
            <div className="model-picker-availability-popover-foot">绿点=成功 · 红点=失败 · 灰点=空槽</div>
        </div>
    ) : null;
    return (
        <Popover ref={popoverRef} open={open} onOpenChange={setOpen} content={content} trigger={["hover", "focus"]} placement="topRight" arrow={false}>
            <span
                className={`model-picker-availability is-${availability?.dataState || "unavailable"}`}
                role="img"
                tabIndex={0}
                aria-label={summary}
                title={summary}
                onClick={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                <ModelRecentHealthTrack availability={availability} />
                <span className="model-picker-availability-label">{hasRuns ? `${successCount}/${recentResults.length}` : label}</span>
            </span>
        </Popover>
    );
}
function modelMenuMeta(model: string, capability?: ModelCapability): { description: string; time?: string } {
    const name = modelOptionName(model).toLowerCase();
    if (capability === "image") {
        if (name.includes("nano banana") || name.includes("nanobanana") || name.includes("imagen")) return { description: "Gemini 高质量图片生成，适合角色和商业成片" };
        if (name.includes("nano") || name.includes("pro")) return { description: "高质量图片生成，适合角色和商业成片" };
        if (name.includes("seedream")) return { description: "快速出图，适合批量探索风格" };
        if (name.includes("gpt") || name.includes("image")) return { description: "通用图片模型，提示词理解稳定" };
        return { description: "图片生成模型" };
    }
    if (capability === "video") {
        if (name.includes("veo") || name.includes("omni flash") || name.includes("omni-flash")) return { description: "Gemini 镜头生成与图生视频，适合成片流程", time: "3m" };
        if (name.includes("seedance") || name.includes("sora")) return { description: "镜头生成与图生视频，适合成片流程", time: "3m" };
        return { description: "视频生成模型", time: "3m" };
    }
    if (capability === "audio") return { description: "语音、音效或音乐生成", time: "20s" };
    if (name.includes("claude")) return { description: "长文本、推理与创意写作", time: "10s" };
    if (name.includes("gemini")) return { description: "多模态理解与快速文本生成", time: "10s" };
    if (name.includes("deepseek")) return { description: "推理、代码和结构化文本", time: "10s" };
    return { description: capability === "text" ? "文本生成模型" : "当前模型", time: "10s" };
}

export function ModelIcon({ config, model, icon }: { config?: AiConfig; model?: string; icon?: string }) {
    return <ModelLogo icon={icon || (config && model ? modelIcon(config, model) : "")} size={14} />;
}
