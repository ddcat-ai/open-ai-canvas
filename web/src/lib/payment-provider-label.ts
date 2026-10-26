/** 支付渠道展示名：去掉协议实现后缀，例如「微信支付 Native」→「微信支付」。 */
export function paymentProviderLabel(name: string) {
    return name.replace(/\s+(Native|Page Pay|QR Code|H5|JSAPI)$/i, "").trim();
}
