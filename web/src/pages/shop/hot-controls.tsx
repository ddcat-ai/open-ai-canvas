import { useState } from "react";
import { DatePicker, Select } from "antd";
import zhCN from "antd/es/date-picker/locale/zh_CN";
import dayjs from "dayjs";
import "dayjs/locale/zh-cn";
import { CalendarDays, Check, ChevronDown, type LucideIcon } from "lucide-react";

function popupRoot(el: HTMLElement) {
    return el.closest<HTMLElement>(".ms-scope") ?? document.body;
}
type ChoiceProps = { name: string; icon: LucideIcon; choices: string[]; value: number; onChange: (index: number) => void; metric?: boolean };
export function HotChoice({ name, icon: Icon, choices, value, onChange, metric }: ChoiceProps) {
    return (
        <Select<number>
            aria-label={name}
            className={"dh-choice" + (metric && value ? " dh-picked" : "")}
            value={choices[value] ? value : 0}
            onChange={onChange}
            prefix={<Icon size={15} />}
            suffixIcon={<ChevronDown size={14} />}
            menuItemSelectedIcon={<Check size={15} />}
            labelRender={({ label }) => (
                <span>
                    {metric && <span className="dh-key">{name}</span>}
                    {label}
                </span>
            )}
            options={choices.map((label, value) => ({ label, value }))}
            virtual={false}
            popupMatchSelectWidth={metric ? 188 : 152}
            classNames={{ popup: { root: "dh-options" } }}
            getPopupContainer={popupRoot}
        />
    );
}
export function HotDate({ date, today, onChange }: { date: string; today: string; onChange: (value: string) => void }) {
    const [open, setOpen] = useState(false);
    const chosen = dayjs(date);
    return (
        <DatePicker
            open={open}
            onOpenChange={setOpen}
            aria-label="截至日期（北京时间）"
            className={"dh-date" + (date ? " dh-picked" : "")}
            classNames={{ popup: { root: "dh-calendar" } }}
            getPopupContainer={popupRoot}
            locale={zhCN}
            placeholder="选择截止日期"
            prefix={<CalendarDays size={15} />}
            suffixIcon={<ChevronDown size={14} />}
            inputReadOnly
            value={chosen.isValid() ? chosen.locale("zh-cn") : null}
            maxDate={dayjs(today)}
            showNow={false}
            onChange={(d) => onChange(d?.format("YYYY-MM-DD") ?? "")}
            renderExtraFooter={() => (
                <div className="dh-calendar-foot">
                    <span>北京时间</span>
                    <button
                        type="button"
                        onClick={() => {
                            onChange(today);
                            setOpen(false);
                        }}
                    >
                        今天
                    </button>
                </div>
            )}
        />
    );
}
