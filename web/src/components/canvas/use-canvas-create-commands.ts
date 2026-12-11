import { useContext } from "react";
import { resolveAddNodeMenuCommands, type AddNodeMenuContext } from "@/lib/canvas/tool-registry";
import { usePluginStore } from "@/stores/use-plugin-store";

import type { CanvasCreateCommand } from "./canvas-create-menu";
import { CloudCanvasWorkspaceContext } from "./cloud-canvas-workspace";

export function useCanvasCreateCommands(context: AddNodeMenuContext, runCommand?: (command: () => void) => void): CanvasCreateCommand[] {
    const { commerceNodesEnabled } = useContext(CloudCanvasWorkspaceContext);
    const installations = usePluginStore((state) => state.installations);
    const pluginStates = usePluginStore((state) => state.pluginStates);
    const enabledPluginIds = new Set(installations.filter((item) => pluginStates[item.manifest.id]?.effectiveEnabled ?? item.enabled).map((item) => item.manifest.id));

    const menuContext = { ...context, commerceNodesEnabled, enabledPluginIds };
    return resolveAddNodeMenuCommands(menuContext).map((command) => ({
        id: command.id,
        label: command.label,
        icon: command.icon,
        badge: command.badge,
        section: command.section,
        onClick: () => {
            const run = () => command.run(menuContext);
            if (runCommand) runCommand(run);
            else run();
        },
    }));
}
