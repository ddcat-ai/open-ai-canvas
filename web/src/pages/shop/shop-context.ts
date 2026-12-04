import { getActiveUserScope } from "@/lib/user-scope";
import { useUserStore } from "@/stores/use-user-store";
export function useShopScope() {
    return useUserStore((state) => state.user?.id) || getActiveUserScope();
}
