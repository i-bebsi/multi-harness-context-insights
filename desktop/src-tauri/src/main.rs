#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::net::TcpStream;
use std::time::{Duration, Instant};
use tauri::Manager;
use tauri::WebviewUrl;
use tauri::WebviewWindowBuilder;
use tauri_plugin_shell::ShellExt;

/// Port the Go engine listens on. Reuse the app default (9120). If you already run
/// the web app locally, set ACI_PORT=9121 (or any free port).
const DEFAULT_PORT: u16 = 9120;

fn main() {
    let port: u16 = std::env::var("ACI_PORT")
        .ok()
        .and_then(|v| v.parse().ok())
        .unwrap_or(DEFAULT_PORT);

    tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .setup(move |app| {
            let data_dir = app.path().app_data_dir().expect("app data dir");
            std::fs::create_dir_all(&data_dir).expect("create app data dir");

            // Spawn the Go engine (sidecar) as a child process. It is stopped when
            // the app exits because the shell command is a child of the app.
            let engine = app.shell().sidecar("auditd").expect("sidecar auditd");
            let engine = engine.args([
                "--host",
                "127.0.0.1",
                "--port",
                &port.to_string(),
                "--db-path",
                data_dir.join("insights.db").to_str().unwrap(),
                "--pricing",
                data_dir.join("pricing.json").to_str().unwrap(),
                "--no-watch",
            ]);
            let _child = engine.spawn().expect("spawn engine sidecar");

            // Wait (up to ~30s) for the engine to accept TCP connections, then
            // create the single window pointing at it. This avoids a blank window
            // when the webview would otherwise load before the sidecar listens.
            let url = format!("http://127.0.0.1:{port}/");
            let deadline = Instant::now() + Duration::from_secs(30);
            while Instant::now() < deadline {
                if TcpStream::connect(("127.0.0.1", port)).is_ok() {
                    break;
                }
                std::thread::sleep(Duration::from_millis(100));
            }

            let webview_url = WebviewUrl::External(url.parse().expect("valid url"));
            let window = WebviewWindowBuilder::new(app, "main", webview_url)
                .inner_size(1280.0, 860.0)
                .title("Harness Insights")
                .build()
                .expect("build main window");
            let _ = window;
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}
