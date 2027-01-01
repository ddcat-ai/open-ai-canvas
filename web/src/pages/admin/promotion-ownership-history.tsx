import { useQuery } from "@tanstack/react-query";
import { Alert, Button, Table, Tag } from "antd";
import { getPromotionOwnershipHistory, type PromotionOwnershipHistory } from "@/services/api/promotion-admin";
import { useUserStore } from "@/stores/use-user-store";
import { beijingTime } from "@/pages/promotion/customers";
const labels = { current: "当前", scheduled: "待生效", history: "历史" };
export function PromotionOwnershipHistoryPanel({ partnerId }: { partnerId: string }) {
 const actorId=useUserStore(s=>s.user?.id);
 const query=useQuery({queryKey:["promotion-ownership-history",actorId,partnerId],queryFn:()=>getPromotionOwnershipHistory(partnerId),retry:false});
 return <section className="space-y-3"><div className="flex items-center justify-between"><h3 className="font-semibold">客户归属历史</h3><Button loading={query.isFetching} onClick={()=>void query.refetch()}>刷新历史</Button></div>{query.error&&<Alert type="error" title={query.error.message}/>}<Table<PromotionOwnershipHistory> rowKey="id" loading={query.isFetching} dataSource={query.data?.items||[]} locale={{emptyText:"暂无归属历史"}} columns={[{title:"客户类型",render:(_,r)=>r.customerType==="company"?"公司":"个人"},{title:"个人客户",render:(_,r)=>r.customerType==="company"?"—":r.customerLabel},{title:"公司名称",render:(_,r)=>r.companyName||"—"},{title:"归属推广人",dataIndex:"partnerId"},{title:"状态",render:(_,row)=><Tag>{labels[row.state]}</Tag>},{title:"归属区间（北京时间）",render:(_,row)=>`${beijingTime(row.startsAt)} ～ ${row.endsAt?beijingTime(row.endsAt):"未设结束时间"}`},{title:"操作人",dataIndex:"operator"},{title:"原因",dataIndex:"reason"}]}/></section>;
}
