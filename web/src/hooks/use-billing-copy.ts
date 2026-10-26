import { useQuery } from "@tanstack/react-query";

import { getBillingCopy } from "@/services/api/billing-copy";

export const billingCopyQueryKey = ["billing-copy"] as const;

export function useBillingCopy() {
    return useQuery({
        queryKey: billingCopyQueryKey,
        queryFn: getBillingCopy,
        staleTime: 5 * 60_000,
    });
}
