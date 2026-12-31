import { App, Button, Form, Input } from "antd";
import { AdminModal } from "@/pages/admin/ui/overlays";
import { Select, Switch } from "@/pages/admin/ui/controls";
import { useEffect, useState } from "react";

import { type LocalUser } from "@/services/api/auth";
import { createAdminUser, updateAdminUser, type AdminUser } from "@/services/api/admin-users";
import { DEFAULT_USER_GROUP_CODE, formatRatioBasisPoints, userGroupCode, type UserGroup } from "@/services/api/user-groups";

type UserFormValues = Pick<LocalUser, "displayName" | "email" | "role" | "status"> & { password?: string; isPromoter: boolean; userGroup: string };

function userGroupOptions(groups: UserGroup[]) {
    return groups.map((group) => ({ value: group.code, label: `${group.name}（倍率 ${formatRatioBasisPoints(group.ratioBasisPoints)}）` }));
}

export function AdminUserEditModal({ user, actorId, groups, onClose, onSaved }: { user: AdminUser | null; actorId?: string; groups: UserGroup[]; onClose: () => void; onSaved: (user: LocalUser) => void }) {
    const { message, modal } = App.useApp();
    const [saving, setSaving] = useState(false);
    const [form] = Form.useForm<UserFormValues>();
    const editingSelf = user?.id === actorId;

    useEffect(() => {
        if (!user) return;
        form.resetFields();
        form.setFieldsValue({
            displayName: user.displayName,
            email: user.email || "",
            role: user.role,
            status: user.status,
            isPromoter: Boolean(user.isPromoter),
            userGroup: userGroupCode(user.userGroup),
        });
    }, [form, user]);

    const close = () => {
        if (saving) return;
        if (!form.isFieldsTouched()) {
            onClose();
            return;
        }
        modal.confirm({
            title: "放弃用户修改？",
            content: "尚未保存的账号、角色或状态修改将丢失。",
            okText: "放弃修改",
            cancelText: "继续编辑",
            okButtonProps: { danger: true },
            onOk: onClose,
        });
    };

    const save = async () => {
        if (!user) return;
        const values = await form.validateFields();
        setSaving(true);
        try {
            const result = await updateAdminUser(user.id, {
                displayName: values.displayName.trim(),
                email: values.email?.trim() || "",
                role: values.role,
                status: values.status,
                isPromoter: values.isPromoter,
                userGroup: values.userGroup,
                ...(values.password?.trim() ? { password: values.password } : {}),
            });
            onSaved(result.user);
            form.resetFields();
            onClose();
            message.success("用户信息已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存用户失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <AdminModal
            title={user ? `编辑用户 · ${user.displayName || user.username}` : "编辑用户"}
            open={Boolean(user)}
            width={640}
            onCancel={close}
            mask={{ closable: !saving }}
            closable={!saving}
            footer={
                <div className="flex justify-end gap-2">
                    <Button disabled={saving} onClick={close}>
                        取消
                    </Button>
                    <Button type="primary" loading={saving} onClick={() => void save()}>
                        保存
                    </Button>
                </div>
            }
        >
            <Form form={form} layout="vertical" requiredMark={false} className="admin-user-form-grid">
                <Form.Item label="用户名">
                    <Input value={user ? `@${user.username}` : ""} disabled />
                </Form.Item>
                <Form.Item name="displayName" label="显示名称" rules={[{ required: true, whitespace: true, message: "请填写显示名称" }]}>
                    <Input placeholder="用户在产品内显示的名称" />
                </Form.Item>
                <Form.Item name="email" label="邮箱" rules={[{ type: "email", message: "请输入有效邮箱" }]}>
                    <Input placeholder="name@example.com" />
                </Form.Item>
                <Form.Item className="is-wide" name="password" label="重置密码" extra="留空表示不修改；保存后该用户已有登录会话会失效。" rules={[{ min: 8, message: "密码至少 8 位" }]}>
                    <Input.Password placeholder="输入新密码以手动重置" autoComplete="new-password" />
                </Form.Item>
                <Form.Item name="role" label="角色" extra={editingSelf ? "不能在此修改当前管理员自己的角色。" : "角色变更会立即影响后台访问权限。"}>
                    <Select
                        disabled={editingSelf}
                        options={[
                            { label: "管理员", value: "admin" },
                            { label: "普通用户", value: "user" },
                        ]}
                    />
                </Form.Item>
                <Form.Item name="status" label="账号状态" extra={editingSelf ? "不能停用当前登录账号。" : "停用后会清除登录态，但保留身份、任务和积分流水。"}>
                    <Select
                        disabled={editingSelf}
                        options={[
                            { label: "已启用", value: "active" },
                            { label: "已停用", value: "disabled" },
                        ]}
                    />
                </Form.Item>
                <Form.Item className="is-wide" name="userGroup" label="基础分组" extra="会员期间使用会员卡绑定的分组。全部会员时段结束后，恢复此处设置的分组。">
                    <Select options={userGroupOptions(groups)} />
                </Form.Item>
                <Form.Item className="is-wide" name="isPromoter" label="推广人" valuePropName="checked" extra="推广中心设为「指定推广人」时，只有推广人能看到推广中心并获得返佣；全民推广时此标记不影响资格。">
                    <Switch />
                </Form.Item>
            </Form>
        </AdminModal>
    );
}

type CreateUserFormValues = {
    username: string;
    displayName: string;
    email?: string;
    password: string;
    role: LocalUser["role"];
    status: LocalUser["status"];
    userGroup: string;
};

export function AdminUserCreateModal({ open, groups, onClose, onCreated }: { open: boolean; groups: UserGroup[]; onClose: () => void; onCreated: (user: AdminUser) => void }) {
    const { message, modal } = App.useApp();
    const [saving, setSaving] = useState(false);
    const [form] = Form.useForm<CreateUserFormValues>();

    useEffect(() => {
        if (!open) return;
        form.resetFields();
        form.setFieldsValue({ role: "user", status: "active", userGroup: DEFAULT_USER_GROUP_CODE });
    }, [form, open]);

    const close = () => {
        if (saving) return;
        if (!form.isFieldsTouched()) {
            onClose();
            return;
        }
        modal.confirm({
            title: "\u653e\u5f03\u6dfb\u52a0\u7528\u6237\uff1f",
            content: "\u5c1a\u672a\u4fdd\u5b58\u7684\u7528\u6237\u4fe1\u606f\u5c06\u4e22\u5931\u3002",
            okText: "\u653e\u5f03\u5e76\u5173\u95ed",
            cancelText: "\u7ee7\u7eed\u7f16\u8f91",
            okButtonProps: { danger: true },
            onOk: onClose,
        });
    };

    const save = async () => {
        const values = await form.validateFields();
        setSaving(true);
        try {
            const result = await createAdminUser({
                username: values.username.trim(),
                displayName: values.displayName.trim(),
                email: values.email?.trim() || "",
                password: values.password,
                role: values.role,
                status: values.status,
                userGroup: values.userGroup,
            });
            onCreated(result.user);
            form.resetFields();
            onClose();
            message.success("\u7528\u6237\u5df2\u521b\u5efa");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "\u521b\u5efa\u7528\u6237\u5931\u8d25");
        } finally {
            setSaving(false);
        }
    };

    return (
        <AdminModal
            title="添加用户"
            open={open}
            width={640}
            onCancel={close}
            mask={{ closable: !saving }}
            closable={!saving}
            footer={
                <div className="flex justify-end gap-2">
                    <Button disabled={saving} onClick={close}>
                        取消
                    </Button>
                    <Button type="primary" loading={saving} onClick={() => void save()}>
                        创建用户
                    </Button>
                </div>
            }
        >
            <Form form={form} layout="vertical" requiredMark={false} className="admin-user-form-grid">
                <Form.Item name="username" label={"\u7528\u6237\u540d"} rules={[{ required: true, whitespace: true, message: "\u8bf7\u8f93\u5165\u7528\u6237\u540d" }]}>
                    <Input placeholder={"3-32 \u4f4d\u5b57\u6bcd\u3001\u6570\u5b57\u3001\u4e0b\u5212\u7ebf\u6216\u8fde\u5b57\u7b26"} />
                </Form.Item>
                <Form.Item name="displayName" label={"\u663e\u793a\u540d\u79f0"} rules={[{ required: true, whitespace: true, message: "\u8bf7\u586b\u5199\u663e\u793a\u540d\u79f0" }]}>
                    <Input placeholder={"\u7528\u6237\u5728\u4ea7\u54c1\u5185\u663e\u793a\u7684\u540d\u79f0"} />
                </Form.Item>
                <Form.Item name="email" label={"\u90ae\u7bb1"} rules={[{ type: "email", message: "\u8bf7\u8f93\u5165\u6709\u6548\u90ae\u7bb1" }]}>
                    <Input placeholder="name@example.com" />
                </Form.Item>
                <Form.Item name="password" label={"\u521d\u59cb\u5bc6\u7801"} rules={[{ required: true, message: "\u8bf7\u8bbe\u7f6e\u521d\u59cb\u5bc6\u7801" }]}>
                    <Input.Password placeholder={"\u81f3\u5c11 8 \u4f4d"} />
                </Form.Item>
                <Form.Item name="role" label={"\u89d2\u8272"}>
                    <Select
                        options={[
                            { label: "\u7ba1\u7406\u5458", value: "admin" },
                            { label: "\u666e\u901a\u7528\u6237", value: "user" },
                        ]}
                    />
                </Form.Item>
                <Form.Item name="status" label={"\u8d26\u53f7\u72b6\u6001"}>
                    <Select
                        options={[
                            { label: "\u5df2\u542f\u7528", value: "active" },
                            { label: "\u5df2\u505c\u7528", value: "disabled" },
                        ]}
                    />
                </Form.Item>
                <Form.Item name="userGroup" label="用户分组">
                    <Select options={userGroupOptions(groups)} />
                </Form.Item>
            </Form>
        </AdminModal>
    );
}
