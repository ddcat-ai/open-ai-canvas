import { useQuery } from "@tanstack/react-query";

import { getBillingCopy, getCustomTopupConfig } from "@/services/api/billing-copy";

export const billingCopyQueryKey = ["billing-copy"] as const;
export const customTopupQueryKey = ["billing-custom-topup"] as const;

export function useBillingCopy() {
    return useQuery({
        queryKey: billingCopyQueryKey,
        queryFn: getBillingCopy,
        staleTime: 5 * 60_000,
    });
}

export function useCustomTopupConfig() {
    return useQuery({
        queryKey: customTopupQueryKey,
        queryFn: getCustomTopupConfig,
        staleTime: 5 * 60_000,
    });
}
