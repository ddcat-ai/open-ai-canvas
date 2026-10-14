import { Checkbox } from "antd";
import { Link } from "react-router";

export const AGREEMENT_NOT_ACCEPTED_MESSAGE = "请先阅读并勾选同意《用户协议》与《隐私协议》";

export function AgreementLinks() {
    return <>
        <Link to="/agreement/user" target="_blank" rel="noopener noreferrer" className="auth-agreement-link">《用户协议》</Link>
        <span className="auth-agreement-label">与</span>
        <Link to="/agreement/privacy" target="_blank" rel="noopener noreferrer" className="auth-agreement-link">《隐私协议》</Link>
    </>;
}

export function AgreementConsentRow({ accepted, onChange }: { accepted: boolean; onChange: (accepted: boolean) => void }) {
    return (
        <div className="auth-agreement-row" data-accepted={accepted ? "true" : "false"}>
            <Checkbox checked={accepted} onChange={(event) => onChange(event.target.checked)}>
                <span className="auth-agreement-label">我已阅读并同意</span>
            </Checkbox>
            <AgreementLinks />
        </div>
    );
}
