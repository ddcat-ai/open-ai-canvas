import { App } from "antd";
import { useEffect, useRef, useState } from "react";

import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { listAdminUsers, type AdminUser } from "@/services/api/auth";

/**
 * 管理端「按用户筛选」下拉的远程搜索：已选用户不在新结果里时保留在首位，过期请求不覆盖新结果。
 */
export function useAdminUserOptions(selectedUserId: string | string[] | undefined) {
    const { message } = App.useApp();
    const [users, setUsers] = useState<AdminUser[]>([]);
    const [search, setSearch] = useState("");
    const [searching, setSearching] = useState(false);
    const debouncedSearch = useDebouncedValue(search.trim(), 250);
    const requestRef = useRef(0);
    const selectedKey = JSON.stringify(Array.isArray(selectedUserId) ? selectedUserId : selectedUserId ? [selectedUserId] : []);

    useEffect(() => {
        const requestId = ++requestRef.current;
        setSearching(true);
        void listAdminUsers({ keyword: debouncedSearch || undefined, page: 1, pageSize: 50 })
            .then((result) => {
                if (requestId !== requestRef.current) return;
                setUsers((current) => {
                    const selectedIds = new Set<string>(JSON.parse(selectedKey));
                    const retained = current.filter((user) => selectedIds.has(user.id) && !result.users.some((resultUser) => resultUser.id === user.id));
                    return [...retained, ...result.users];
                });
            })
            .catch((error) => {
                if (requestId === requestRef.current) message.error(error instanceof Error ? error.message : "搜索用户失败");
            })
            .finally(() => {
                if (requestId === requestRef.current) setSearching(false);
            });
        return () => {
            requestRef.current += 1;
        };
    }, [debouncedSearch, message, selectedKey]);

    return {
        options: users.map((user) => ({ value: user.id, label: user.displayName ? `${user.displayName}（${user.username}）` : user.username })),
        searching,
        onSearch: setSearch,
    };
}
