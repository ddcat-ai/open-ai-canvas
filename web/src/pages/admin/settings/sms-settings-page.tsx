import { AdminPageFrame } from "../components/admin-shell";
import SmsSettingsPanel from "../components/sms-settings-panel";

export default function SmsSettingsPage() {
    return (
        <AdminPageFrame title="短信服务" description="配置短信服务商、发送参数和验证码风控策略" scroll>
            <SmsSettingsPanel />
        </AdminPageFrame>
    );
}
