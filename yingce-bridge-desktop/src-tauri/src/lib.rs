use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::io::{BufRead, BufReader};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::sync::{Arc, Mutex};
use tauri::menu::{Menu, MenuItem};
use tauri::tray::TrayIconBuilder;
use tauri::{Manager, State, WindowEvent};
use tokio::io::{AsyncReadExt, AsyncWriteExt};

#[derive(Clone, Debug, Deserialize, Serialize)]
struct IpcHandshake {
    network: String,
    address: String,
    secret: String,
}

#[derive(Default)]
struct BridgeState {
    handshake: Arc<Mutex<Option<IpcHandshake>>>,
    sidecar: Arc<Mutex<Option<Child>>>,
}

fn find_sidecar_path() -> Result<PathBuf, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    let dir = exe.parent().ok_or("cannot resolve app dir")?;
    let names = if cfg!(windows) {
        vec!["yingce-bridge.exe", "yingce-bridge-x86_64-pc-windows-msvc.exe"]
    } else {
        vec!["yingce-bridge", "yingce-bridge-aarch64-apple-darwin", "yingce-bridge-x86_64-apple-darwin"]
    };
    for name in names {
        let cand = dir.join(name);
        if cand.exists() {
            return Ok(cand);
        }
    }
    Err("未找到随包附带的 yingce-bridge sidecar 可执行文件".to_string())
}

fn spawn_sidecar(state: &BridgeState) -> Result<(), String> {
    let bin = find_sidecar_path()?;
    let mut cmd = Command::new(bin);
    cmd.arg("desktop-serve")
        .stdout(Stdio::piped())
        .stderr(Stdio::inherit());
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        cmd.creation_flags(0x08000000); // CREATE_NO_WINDOW
    }
    let mut child = cmd.spawn().map_err(|e| format!("启动 yingce-bridge 核心失败: {e}"))?;
    let stdout = child.stdout.take().ok_or("sidecar stdout unavailable")?;
    let hs_slot = state.handshake.clone();
    std::thread::spawn(move || {
        let reader = BufReader::new(stdout);
        let mut ready = false;
        for line in reader.lines().map_while(Result::ok) {
            if !ready {
                if let Some(json_str) = line.strip_prefix("YINGCE_BRIDGE_IPC=") {
                    if let Ok(hs) = serde_json::from_str::<IpcHandshake>(json_str) {
                        if let Ok(mut guard) = hs_slot.lock() {
                            *guard = Some(hs);
                        }
                        ready = true;
                    }
                }
            }
            // Keep draining stdout until EOF so any subsequent sidecar write cannot hit SIGPIPE.
        }
    });
    if let Ok(mut guard) = state.sidecar.lock() {
        *guard = Some(child);
    }
    Ok(())
}

async fn ipc_call(hs: &IpcHandshake, method: &str, path: &str, body: Option<Value>) -> Result<Value, String> {
    if hs.network == "tcp" {
        let client = reqwest::Client::builder()
            .no_proxy()
            .build()
            .map_err(|e| e.to_string())?;
        let url = format!("http://{}{}", hs.address, path);
        let mut req = match method {
            "POST" => client.post(url),
            "PUT" => client.put(url),
            _ => client.get(url),
        };
        req = req.header("X-Bridge-IPC-Secret", &hs.secret);
        if let Some(payload) = body {
            req = req.json(&payload);
        }
        let resp = req.send().await.map_err(|e| e.to_string())?;
        let text = resp.text().await.map_err(|e| e.to_string())?;
        return serde_json::from_str(&text).map_err(|e| format!("{e}: {text}"));
    }
    #[cfg(unix)]
    {
        let mut stream = tokio::net::UnixStream::connect(&hs.address)
            .await
            .map_err(|e| format!("连接本地 Bridge IPC 失败: {e}"))?;
        let payload_bytes = match body {
            Some(v) => serde_json::to_vec(&v).map_err(|e| e.to_string())?,
            None => Vec::new(),
        };
        let req = format!(
            "{method} {path} HTTP/1.0\r\nHost: localhost\r\nX-Bridge-IPC-Secret: {}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
            hs.secret,
            payload_bytes.len()
        );
        stream.write_all(req.as_bytes()).await.map_err(|e| e.to_string())?;
        if !payload_bytes.is_empty() {
            stream.write_all(&payload_bytes).await.map_err(|e| e.to_string())?;
        }
        let mut buf = Vec::new();
        stream.read_to_end(&mut buf).await.map_err(|e| e.to_string())?;
        let raw = String::from_utf8_lossy(&buf);
        let body_str = raw.split_once("\r\n\r\n").map(|(_, b)| b).unwrap_or("");
        serde_json::from_str(body_str).map_err(|e| format!("{e}: {body_str}"))
    }
    #[cfg(not(unix))]
    {
        Err("当前平台不支持 Unix socket IPC".to_string())
    }
}

fn current_handshake(state: &State<BridgeState>) -> Result<IpcHandshake, String> {
    state
        .handshake
        .lock()
        .map_err(|_| "lock poisoned".to_string())?
        .clone()
        .ok_or_else(|| "yingce-bridge 核心仍在启动，请稍候".to_string())
}

#[tauri::command]
async fn bridge_status(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "GET", "/status", None).await
}

#[tauri::command]
async fn bridge_pair_start(state: State<'_, BridgeState>, server_origin: String) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "POST", "/pair/start", Some(serde_json::json!({ "serverOrigin": server_origin }))).await
}

#[tauri::command]
async fn bridge_unpair(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "POST", "/unpair", None).await
}

#[tauri::command]
async fn bridge_get_grant(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "GET", "/grant", None).await
}

#[tauri::command]
async fn bridge_save_grant(state: State<'_, BridgeState>, grant: Value) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "PUT", "/grant", Some(grant)).await
}

#[tauri::command]
async fn bridge_get_mcp(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "GET", "/mcp", None).await
}

#[tauri::command]
async fn bridge_save_mcp(state: State<'_, BridgeState>, config: Value) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "PUT", "/mcp", Some(config)).await
}

#[tauri::command]
async fn bridge_attempts(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "GET", "/attempts", None).await
}

#[tauri::command]
async fn bridge_logs(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "GET", "/logs", None).await
}

#[tauri::command]
async fn bridge_resolve_elevation(state: State<'_, BridgeState>, attempt_id: String, decision: String) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "POST", "/elevations/resolve", Some(serde_json::json!({ "attemptId": attempt_id, "decision": decision }))).await
}

#[tauri::command]
async fn bridge_cancel_local(state: State<'_, BridgeState>, attempt_id: String) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "POST", "/jobs/cancel", Some(serde_json::json!({ "attemptId": attempt_id }))).await
}

#[tauri::command]
async fn bridge_get_adapters(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "GET", "/adapters", None).await
}

#[tauri::command]
async fn bridge_save_adapters(state: State<'_, BridgeState>, config: Value) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "PUT", "/adapters", Some(config)).await
}

#[tauri::command]
async fn bridge_detect_adapters(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "GET", "/adapters/detect", None).await
}

#[tauri::command]
async fn bridge_doctor(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "GET", "/doctor", None).await
}

#[tauri::command]
async fn bridge_cloud_overview(state: State<'_, BridgeState>, force: Option<bool>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    let path = if force.unwrap_or(false) {
        "/cloud/overview?force=1"
    } else {
        "/cloud/overview"
    };
    ipc_call(&hs, "GET", path, None).await
}

#[tauri::command]
async fn bridge_agent_setup_status(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "GET", "/agent-setup/status", None).await
}

#[tauri::command]
async fn bridge_install_cli(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "POST", "/agent-setup/install-cli", Some(serde_json::json!({}))).await
}

#[tauri::command]
async fn bridge_install_skill(state: State<'_, BridgeState>, target: String) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "POST", "/agent-setup/install-skill", Some(serde_json::json!({ "target": target }))).await
}

#[tauri::command]
async fn bridge_install_mcp(state: State<'_, BridgeState>, target: String) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "POST", "/agent-setup/install-mcp", Some(serde_json::json!({ "target": target }))).await
}

#[tauri::command]
async fn bridge_test_cloud(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "POST", "/agent-setup/test-cloud", Some(serde_json::json!({}))).await
}

#[tauri::command]
async fn bridge_open_url(state: State<'_, BridgeState>, url: String) -> Result<Value, String> {
    let hs = current_handshake(&state)?;
    ipc_call(&hs, "POST", "/open-url", Some(serde_json::json!({ "url": url }))).await
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    let state = BridgeState::default();
    let _ = spawn_sidecar(&state);
    let sidecar_ref = state.sidecar.clone();

    tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_autostart::init(tauri_plugin_autostart::MacosLauncher::LaunchAgent, Some(vec![])))
        .manage(state)
        .setup(|app| {
            let show = MenuItem::with_id(app, "show", "打开影策 Bridge", true, None::<&str>)?;
            let quit = MenuItem::with_id(app, "quit", "退出后台服务", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&show, &quit])?;
            let _tray = TrayIconBuilder::new()
                .menu(&menu)
                .on_menu_event(|app, event| match event.id.as_ref() {
                    "show" => {
                        if let Some(w) = app.get_webview_window("main") {
                            let _ = w.show();
                            let _ = w.set_focus();
                        }
                    }
                    "quit" => {
                        app.exit(0);
                    }
                    _ => {}
                })
                .build(app)?;
            Ok(())
        })
        .on_window_event(|window, event| {
            // Closing the window keeps the sidecar running in the tray.
            if let WindowEvent::CloseRequested { api, .. } = event {
                let _ = window.hide();
                api.prevent_close();
            }
        })
        .invoke_handler(tauri::generate_handler![
            bridge_status,
            bridge_pair_start,
            bridge_unpair,
            bridge_get_grant,
            bridge_save_grant,
            bridge_get_mcp,
            bridge_save_mcp,
            bridge_attempts,
            bridge_logs,
            bridge_resolve_elevation,
            bridge_cancel_local,
            bridge_get_adapters,
            bridge_save_adapters,
            bridge_detect_adapters,
            bridge_doctor,
            bridge_cloud_overview,
            bridge_agent_setup_status,
            bridge_install_cli,
            bridge_install_skill,
            bridge_install_mcp,
            bridge_test_cloud,
            bridge_open_url,
        ])
        .build(tauri::generate_context!())
        .expect("error while building Yingce Bridge desktop shell")
        .run(move |_app, event| {
            if matches!(event, tauri::RunEvent::Exit) {
                if let Ok(mut guard) = sidecar_ref.lock() {
                    if let Some(mut child) = guard.take() {
                        let _ = child.kill();
                    }
                }
            }
        });
}
