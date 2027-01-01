import type { DragEvent } from "react";
import { AudioLines, Clapperboard, Folder, FolderOpen, History, Image, ListChecks, Plus, ScanSearch, Video } from "lucide-react";
import { CANVAS_CREATE_NODE_DND_TYPE, isCanvasCreateCommandDraggable } from "@/lib/canvas/canvas-create-node-drag";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import type { CanvasCreateCommand } from "./canvas-create-menu";

export type WorkspaceActionTab = "library" | "create" | "commands" | "director";
export type WorkspaceTab = WorkspaceActionTab | "nodes" | "assets" | "tasks" | "history";

export interface WorkspaceActions {
    commands: CanvasCreateCommand[];
    showAssets: () => void;
    search: () => void;
    openShot: (node: CanvasNodeData) => void;
    openEditor: () => void;
}

type ActionProps = {
    tab: WorkspaceActionTab;
    title: string;
    actions: WorkspaceActions;
    nodes: CanvasNodeData[];
    onProjectAssets?: () => void;
    onAssets: () => void;
    onFocus: (id: string) => void;
    onTab: (tab: WorkspaceTab) => void;
    onRun: (callback: () => void) => void;
};

export function CanvasWorkspaceActions({ tab, title, actions, nodes, onProjectAssets, onAssets, onFocus, onTab, onRun }: ActionProps) {
    const { commands } = actions;
    const showCreate = tab === "create" || tab === "commands";
    const shots = tab === "director";
    const creation = commands.filter((command) => command.section === "node" || command.section === "workflow");
    const entries = shots ? commands.filter((command) => command.id === "previs") : creation;
    const items = showCreate
        ? []
        : nodes.filter((node) => {
              if (shots) return !!node.metadata?.previsSceneId;
              if (!node.metadata?.content) return false;
              return node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Audio;
          });
    return (
        <>
            <header className="canvas-workspace-action-title">{title}</header>
            <div className="canvas-workspace-action-list thin-scrollbar" data-canvas-wheel-scroll>
                {tab === "library" ? (
                    <>
                        <button type="button" onClick={() => onRun(actions.showAssets)}>
                            <Folder />
                            画布资产
                        </button>
                        {onProjectAssets && (
                            <button type="button" onClick={() => onRun(onProjectAssets)}>
                                <FolderOpen />
                                项目资产
                            </button>
                        )}
                        <button type="button" onClick={() => onRun(onAssets)}>
                            <Image />
                            我的素材库
                        </button>
                    </>
                ) : (
                    <>
                        {tab === "commands" && (
                            <>
                                <button type="button" onClick={() => onRun(actions.search)}>
                                    <ScanSearch />
                                    搜索画布节点
                                </button>
                                <button type="button" onClick={() => onTab("tasks")}>
                                    <ListChecks />
                                    任务
                                </button>
                                <button type="button" onClick={() => onTab("history")}>
                                    <History />
                                    历史
                                </button>
                                {commands
                                    .filter((command) => command.section === "project" || command.section === "resource")
                                    .map((command) => (
                                        <button type="button" key={command.id} onClick={() => onRun(command.onClick)}>
                                            {command.icon}
                                            {command.label}
                                        </button>
                                    ))}
                                <h3>添加节点</h3>
                            </>
                        )}
                        {entries.map((command) => {
                            const draggable = !shots && isCanvasCreateCommandDraggable(command);
                            return (
                                <button
                                    type="button"
                                    key={command.id}
                                    draggable={draggable}
                                    className={draggable ? "cursor-grab active:cursor-grabbing" : undefined}
                                    title={draggable ? `${command.label}（点击添加，或拖入画布指定位置）` : undefined}
                                    onDragStart={
                                        draggable
                                            ? (event: DragEvent<HTMLButtonElement>) => {
                                                  event.dataTransfer.setData(CANVAS_CREATE_NODE_DND_TYPE, command.id);
                                                  event.dataTransfer.effectAllowed = "copy";
                                              }
                                            : undefined
                                    }
                                    onClick={() => onRun(command.onClick)}
                                >
                                    {shots ? <Plus /> : command.icon}
                                    {shots ? "新建预演镜头" : command.label}
                                    {command.badge && <small>{command.badge}</small>}
                                </button>
                            );
                        })}
                    </>
                )}
                {!showCreate && (
                    <>
                        <h3>{shots ? "预演镜头" : "画布中的素材"}</h3>
                        {!items.length && <p>{shots ? "暂无预演镜头" : "画布中还没有图片、视频或音频。"}</p>}
                        {items.map((node) => {
                            const Icon = shots ? Clapperboard : node.type === CanvasNodeType.Video ? Video : node.type === CanvasNodeType.Audio ? AudioLines : Image;
                            const run = () => (shots ? actions.openShot(node) : onFocus(node.id));
                            return (
                                <button type="button" key={node.id} onClick={() => onRun(run)} title={node.title}>
                                    <Icon />
                                    <span>{node.title}</span>
                                </button>
                            );
                        })}
                    </>
                )}
            </div>
        </>
    );
}
