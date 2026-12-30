import { createContext, useContext, useLayoutEffect, useRef, useState, type ComponentType, type ReactNode } from "react";

export const workspaceSearchShortcut = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘K" : "Ctrl K";

export type WorkspaceCommand = {
    id: string;
    title: string;
    hint?: string;
    icon: ComponentType<{ className?: string; strokeWidth?: number }>;
    run: () => void;
};

const OpenPaletteContext = createContext<(() => void) | undefined>(undefined);
const CommandsContext = createContext<WorkspaceCommand[]>([]);
const SetCommandsContext = createContext<((commands: WorkspaceCommand[]) => void) | undefined>(undefined);

export function useWorkspaceCommands(commands: WorkspaceCommand[]) {
    const setCommands = useContext(SetCommandsContext);
    useLayoutEffect(() => {
        setCommands?.(commands);
        return () => setCommands?.([]);
    }, [commands, setCommands]);
    return useContext(OpenPaletteContext);
}

export function usePageCommands() {
    return useContext(CommandsContext);
}

const WorkspaceTopBarMountContext = createContext<HTMLElement | null | undefined>(undefined);
const WorkspaceTopBarMountSetterContext = createContext<(node: HTMLElement | null) => void>(() => undefined);

export function WorkspaceTopBarExtensionProvider({ children, onOpenPalette }: { children: ReactNode; onOpenPalette?: () => void }) {
    const [mount, setMount] = useState<HTMLElement | null>(null);
    const [commands, setCommands] = useState<WorkspaceCommand[]>([]);

    return (
        <WorkspaceTopBarMountSetterContext.Provider value={setMount}>
            <WorkspaceTopBarMountContext.Provider value={mount}>
                <OpenPaletteContext value={onOpenPalette}>
                    <CommandsContext value={commands}>
                        <SetCommandsContext value={setCommands}>{children}</SetCommandsContext>
                    </CommandsContext>
                </OpenPaletteContext>
            </WorkspaceTopBarMountContext.Provider>
        </WorkspaceTopBarMountSetterContext.Provider>
    );
}

export function WorkspaceTopBarExtensionSlot() {
    const setMount = useContext(WorkspaceTopBarMountSetterContext);
    const ref = useRef<HTMLDivElement>(null);

    useLayoutEffect(() => {
        setMount(ref.current);
        return () => setMount(null);
    }, [setMount]);

    return <div className="app-workspace-topbar-extension" ref={ref} />;
}

export function useWorkspaceTopBarMount() {
    return useContext(WorkspaceTopBarMountContext);
}
