import { Button } from "antd";
import { RefreshCw, UserPlus } from "lucide-react";
import { useState } from "react";

import { useAdminContext } from "../admin-context";
import { AdminPageFrame } from "../components/admin-shell";
import UsersPanel from "./users-panel";

export default function UsersPage() {
    const { updateUserReference } = useAdminContext();
    const [createOpen, setCreateOpen] = useState(false);
    const [refreshToken, setRefreshToken] = useState(0);

    return (
        <AdminPageFrame
            title="用户管理"
            description="账号、角色、分组与状态管理"
            actions={
                <>
                    <Button icon={<RefreshCw className="size-4" />} onClick={() => setRefreshToken((value) => value + 1)}>
                        刷新
                    </Button>
                    <Button type="primary" icon={<UserPlus className="size-4" />} onClick={() => setCreateOpen(true)}>
                        添加用户
                    </Button>
                </>
            }
        >
            <UsersPanel createOpen={createOpen} onCreateOpenChange={setCreateOpen} refreshToken={refreshToken} onUserChanged={updateUserReference} />
        </AdminPageFrame>
    );
}
