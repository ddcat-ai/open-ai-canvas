import { http } from "./request";
export interface PromotionInvitation {
    id: string;
    status: "pending" | "accepted" | "rejected" | "revoked";
    createdAt: string;
    respondedAt?: string;
    revokedAt?: string;
}
export interface PromotionInvitationInput {
    account: string;
    rateBasisPoints: number;
    capBasisPoints: number;
}
export const getPromotionInvitations = (sent: boolean) => http.get<{ items: PromotionInvitation[] }>(sent ? "/promotion/invitations/sent" : "/promotion/invitations");
export const invitePromotionPartner = (input: PromotionInvitationInput) => http.post<PromotionInvitation>("/promotion/invitations", input);
export const respondPromotionInvitation = (id: string, action: "accept" | "reject" | "revoke", confirmed = false) => http.post<{ success: boolean }>(`/promotion/invitations/${encodeURIComponent(id)}/${action}`, action === "accept" ? { confirmed } : {});
