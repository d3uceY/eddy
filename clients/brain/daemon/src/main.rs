//! The Rust side of the Windows port's brain.
//!
//! The Go server owns the WebSocket, MCP, deciders and mode policy. This
//! sidecar owns the streaming line grammar and the gate's hard rules; both are
//! the already parity-tested Rust implementations from eddy-lines and
//! eddy-gate. JSON Lines on stdin/stdout is the uncoupled, cgo-free ABI.
//!
//! Request:  {"id":1,"op":"parse_line","line":"click 10 20","width":800,"height":600}
//! Response: {"id":1,"ok":true,"value":{...}}
//!
//! Every response is one line. A handler error is {"ok":false,"error":"..."};
//! the process keeps serving. Nothing is logged on stdout except responses.

use std::collections::HashMap;
use std::io::{self, BufRead, Write};

use eddy_gate::rules::reported_held;
use eddy_gate::{Command as GateCommand, Platform, Rules, Verdict};
use eddy_lines::{Elements, LineParser, parse_line};
use serde_json::{Value, json};

fn main() {
    let stdin = io::stdin();
    let stdout = io::stdout();
    let mut out = io::BufWriter::new(stdout.lock());
    let mut state = State::default();

    for line in stdin.lock().lines() {
        let line = match line {
            Ok(l) => l,
            Err(e) => {
                eprintln!("eddy-brain-rs: stdin: {e}");
                break;
            }
        };
        if line.trim().is_empty() {
            continue;
        }
        let response = match serde_json::from_str::<Value>(&line) {
            Ok(req) => dispatch(&mut state, &req),
            Err(e) => json!({"id": Value::Null, "ok": false, "error": format!("invalid JSON: {e}")}),
        };
        if serde_json::to_writer(&mut out, &response).is_err() {
            break;
        }
        if out.write_all(b"\n").is_err() || out.flush().is_err() {
            break;
        }
    }
}

#[derive(Default)]
struct State {
    next: i64,
    streams: HashMap<String, LineParser>,
    gates: HashMap<String, GateState>,
}

struct GateState {
    rules: Rules,
    confirmations: bool,
}

fn dispatch(state: &mut State, req: &Value) -> Value {
    let id = req.get("id").cloned().unwrap_or(Value::Null);
    match handle(state, req) {
        Ok(v) => json!({"id": id, "ok": true, "value": v}),
        Err(e) => json!({"id": id, "ok": false, "error": e}),
    }
}

fn handle(state: &mut State, req: &Value) -> Result<Value, String> {
    let op = req.get("op").and_then(Value::as_str).ok_or("missing op")?;
    match op {
        "ping" => Ok(json!("pong")),
        "parse_line" => {
            let line = str_arg(req, "line")?;
            let elements = parse_elements_opt(req.get("elements"))?;
            let windows = windows_keys(req);
            let p = parse_line(
                line,
                opt_i64(req, "width")?,
                opt_i64(req, "height")?,
                req.get("index").and_then(Value::as_i64).unwrap_or(0),
                elements.as_ref(),
                windows,
            );
            Ok(p.map_or(Value::Null, |p| p.to_json()))
        }
        "stream_new" => {
            let space = req.get("space").and_then(Value::as_str).unwrap_or("pixels");
            let elements = parse_elements_opt(req.get("elements"))?;
            let parser = LineParser::new(
                opt_i64(req, "width")?,
                opt_i64(req, "height")?,
                space,
                elements,
                windows_keys(req),
            )?;
            state.next += 1;
            let handle = format!("s{}", state.next);
            state.streams.insert(handle.clone(), parser);
            Ok(json!({"handle": handle}))
        }
        "stream_feed" => {
            let handle = str_arg(req, "handle")?;
            let chunk = str_arg(req, "chunk")?;
            let parser = state.streams.get_mut(handle).ok_or("unknown stream handle")?;
            let items: Vec<Value> = parser.feed(chunk).iter().map(|p| p.to_json()).collect();
            Ok(stream_snapshot(parser, items))
        }
        "stream_flush" => {
            let handle = str_arg(req, "handle")?;
            let parser = state.streams.get_mut(handle).ok_or("unknown stream handle")?;
            let items: Vec<Value> = parser.flush().iter().map(|p| p.to_json()).collect();
            Ok(stream_snapshot(parser, items))
        }
        "stream_drop" => {
            let handle = str_arg(req, "handle")?;
            Ok(json!(state.streams.remove(handle).is_some()))
        }
        "gate_new" => {
            let platform = Platform::parse(str_arg(req, "platform")?).ok_or("unknown platform")?;
            let mut rules = Rules::new(platform);
            if let Some(mode) = req.get("mode").and_then(Value::as_str) {
                if mode != "mutating" && mode != "off" {
                    return Err("mode must be mutating or off".into());
                }
                rules.mode = mode.into();
            }
            if let Some(held) = string_array(req.get("held"))? {
                rules.held = reported_held(Some(&held), windows_keys(req));
            }
            state.next += 1;
            let handle = format!("g{}", state.next);
            let confirmations = req.get("confirmations").and_then(Value::as_bool).unwrap_or(true);
            state.gates.insert(handle.clone(), GateState { rules, confirmations });
            Ok(json!({"handle": handle}))
        }
        "gate_check" => {
            let handle = str_arg(req, "handle")?;
            let cmd = gate_command(req.get("command").ok_or("missing command")?)?;
            // `held` is the client's report (client.state), not gate names:
            // map ctrl/alt/win and mouse_left the same way WireGate does.
            let held: Vec<String> = string_array(req.get("held"))?
                .map(|names| reported_held(Some(&names), windows_keys(req)).into_iter().collect())
                .unwrap_or_default();
            let gate = state.gates.get(handle).ok_or("unknown gate handle")?;
            let verdict = gate.rules.rule_check(&cmd, &held);
            let plain = verdict.as_ref().map(verdict_json).unwrap_or(Value::Null);
            let without = if gate.confirmations {
                Value::Null
            } else if let Some(v) = &verdict {
                json!(verdict_json(&gate.rules.without_confirmations(&cmd, v.clone(), &held)))
            } else {
                Value::Null
            };
            Ok(json!({
                "verdict": plain,
                "needs_risk_check": gate.rules.needs_risk_check(&cmd, &held),
                "closes": gate.rules.closes(&cmd, &held),
                "without_confirmations": without,
                "held": gate.rules.held.iter().cloned().collect::<Vec<_>>(),
            }))
        }
        "gate_commit" => {
            let handle = str_arg(req, "handle")?;
            let cmd = gate_command(req.get("command").ok_or("missing command")?)?;
            let gate = state.gates.get_mut(handle).ok_or("unknown gate handle")?;
            gate.rules.note_ran(&cmd);
            Ok(json!({"held": gate.rules.held.iter().cloned().collect::<Vec<_>>()}))
        }
        "gate_drop" => {
            let handle = str_arg(req, "handle")?;
            Ok(json!(state.gates.remove(handle).is_some()))
        }
        _ => Err(format!("unknown op: {op}")),
    }
}

fn stream_snapshot(p: &LineParser, items: Vec<Value>) -> Value {
    json!({
        "items": items,
        "count": p.count,
        "prose_count": p.prose.len(),
        "buffer": p.buffer,
    })
}

fn verdict_json(v: &Verdict) -> Value {
    json!({"action": v.action.as_str(), "reason": v.reason})
}

fn str_arg<'a>(v: &'a Value, key: &str) -> Result<&'a str, String> {
    v.get(key)
        .and_then(Value::as_str)
        .ok_or_else(|| format!("missing or non-string {key}"))
}

fn opt_i64(v: &Value, key: &str) -> Result<Option<i64>, String> {
    match v.get(key) {
        None | Some(Value::Null) => Ok(None),
        Some(x) => x
            .as_i64()
            .map(Some)
            .ok_or_else(|| format!("{key} must be an integer or null")),
    }
}

fn windows_keys(v: &Value) -> bool {
    v.get("windows_keys").and_then(Value::as_bool).unwrap_or(cfg!(windows))
}

fn string_array(v: Option<&Value>) -> Result<Option<Vec<String>>, String> {
    match v {
        None | Some(Value::Null) => Ok(None),
        Some(Value::Array(a)) => a
            .iter()
            .map(|x| {
                x.as_str()
                    .map(str::to_string)
                    .ok_or_else(|| "array must contain strings".into())
            })
            .collect::<Result<Vec<_>, _>>()
            .map(Some),
        _ => Err("expected an array of strings".into()),
    }
}

fn parse_elements_opt(v: Option<&Value>) -> Result<Option<Elements>, String> {
    match v {
        None | Some(Value::Null) => Ok(None),
        Some(v) => parse_elements(v).map(Some),
    }
}

fn parse_elements(v: &Value) -> Result<Elements, String> {
    let table = v.get("table").cloned().unwrap_or(Value::Null);
    let items_v = v
        .get("items")
        .and_then(Value::as_object)
        .ok_or("elements.items must be an object")?;
    let mut items = std::collections::BTreeMap::new();
    for (k, el) in items_v {
        let n: i64 = k.parse().map_err(|_| format!("element key is not a number: {k}"))?;
        if !el.is_object() {
            return Err(format!("element {k} must be an object"));
        }
        items.insert(n, el.clone());
    }
    Ok(Elements { table, items })
}

fn gate_command(v: &Value) -> Result<GateCommand, String> {
    let verb = v
        .get("verb")
        .and_then(Value::as_str)
        .ok_or("command.verb must be a string")?;
    let args = v.get("args").and_then(Value::as_object);
    let arg = |k: &str| args.and_then(|a| a.get(k));
    Ok(GateCommand {
        verb: verb.to_string(),
        text: arg("text").and_then(Value::as_str).map(str::to_string),
        keys: arg("keys")
            .and_then(|x| x.as_array())
            .map(|a| a.iter().filter_map(|x| x.as_str().map(str::to_string)).collect()),
        key: arg("key").and_then(Value::as_str).map(str::to_string),
        modifier: arg("modifier").and_then(Value::as_bool),
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn req(state: &mut State, v: Value) -> Result<Value, String> {
        let r = dispatch(state, &v);
        if r["ok"] == true {
            Ok(r["value"].clone())
        } else {
            Err(r["error"].as_str().unwrap_or("error").to_string())
        }
    }

    #[test]
    fn ping_and_unknown() {
        let mut s = State::default();
        assert_eq!(req(&mut s, json!({"id":1,"op":"ping"})).unwrap(), json!("pong"));
        assert!(req(&mut s, json!({"id":2,"op":"nope"})).is_err());
    }

    #[test]
    fn parse_line_shapes_match_reference_json() {
        let mut s = State::default();
        let v = req(
            &mut s,
            json!({"id":1,"op":"parse_line","line":"click 10 20","width":100,"height":100}),
        )
        .unwrap();
        assert_eq!(v["verb"], "click");
        assert_eq!(v["args"]["x"], 10);
        assert_eq!(v["args"]["y"], 20);
        let t = req(&mut s, json!({"op":"parse_line","line":"type \"hi\""})).unwrap();
        assert_eq!(t["verb"], "type");
        assert_eq!(t["args"]["text"], "hi");
        let none = req(&mut s, json!({"op":"parse_line","line":"This is prose."})).unwrap();
        assert!(none.is_null());
        let rej = req(&mut s, json!({"op":"parse_line","line":"wait 999999"})).unwrap();
        assert_eq!(rej["rejected"], true);
    }

    #[test]
    fn stream_feed_keeps_partial_line_across_chunks() {
        let mut s = State::default();
        let h = req(&mut s, json!({"op":"stream_new","width":100,"height":100})).unwrap()["handle"].clone();
        let a = req(&mut s, json!({"op":"stream_feed","handle":h,"chunk":"click 10 2"})).unwrap();
        assert_eq!(a["items"].as_array().unwrap().len(), 0);
        assert_eq!(a["buffer"], "click 10 2");
        let b = req(
            &mut s,
            json!({"op":"stream_feed","handle":h,"chunk":"0\ntype \"hi\"\n"}),
        )
        .unwrap();
        assert_eq!(b["items"].as_array().unwrap().len(), 2);
        assert_eq!(b["items"][0]["verb"], "click");
        assert_eq!(b["items"][1]["args"]["text"], "hi");
        let c = req(&mut s, json!({"op":"stream_flush","handle":h})).unwrap();
        assert_eq!(c["items"].as_array().unwrap().len(), 0);
    }

    #[test]
    fn norm1000_uses_frame_size() {
        let mut s = State::default();
        let h = req(
            &mut s,
            json!({"op":"stream_new","width":200,"height":100,"space":"norm1000"}),
        )
        .unwrap()["handle"]
            .clone();
        let a = req(&mut s, json!({"op":"stream_feed","handle":h,"chunk":"click 500 500\n"})).unwrap();
        assert_eq!(a["items"][0]["args"]["x"], 100);
        assert_eq!(a["items"][0]["args"]["y"], 50);
    }

    #[test]
    fn element_lines_need_a_table_and_resolve_it() {
        let mut s = State::default();
        let none = req(&mut s, json!({"op":"parse_line","line":"press #1"})).unwrap();
        assert_eq!(none["rejected"], true);
        let el = json!({"table":"t1","items":{"1":{"role":"AXButton","title":"OK","x":0,"y":0,"w":10,"h":10}}});
        let v = req(&mut s, json!({"op":"parse_line","line":"press #1","elements":el})).unwrap();
        assert_eq!(v["verb"], "el_press");
    }

    #[test]
    fn gate_denies_shell_and_asks_for_close() {
        let mut s = State::default();
        let h = req(&mut s, json!({"op":"gate_new","platform":"windows"})).unwrap()["handle"].clone();
        let deny = req(
            &mut s,
            json!({"op":"gate_check","handle":h,"command":{"verb":"type","args":{"text":"rm -rf /"}}}),
        )
        .unwrap();
        assert_eq!(deny["verdict"]["action"], "deny");
        let close = req(
            &mut s,
            json!({"op":"gate_check","handle":h,"command":{"verb":"press","args":{"keys":["control","w"]}}}),
        )
        .unwrap();
        assert_eq!(close["verdict"]["action"], "confirm");
        assert!(close["closes"].is_string());
        // confirmations=false never turns a close shortcut into allow
        let h2 = req(
            &mut s,
            json!({"op":"gate_new","platform":"windows","confirmations":false}),
        )
        .unwrap()["handle"]
            .clone();
        let a = req(
            &mut s,
            json!({"op":"gate_check","handle":h2,"command":{"verb":"press","args":{"keys":["control","return"]}}}),
        )
        .unwrap();
        assert_eq!(a["without_confirmations"]["action"], "allow");
        let close2 = req(
            &mut s,
            json!({"op":"gate_check","handle":h2,"command":{"verb":"press","args":{"keys":["control","w"]}}}),
        )
        .unwrap();
        assert_eq!(close2["without_confirmations"]["action"], "confirm");
    }

    #[test]
    fn gate_commit_remembers_held_keys() {
        let mut s = State::default();
        let h = req(&mut s, json!({"op":"gate_new","platform":"windows"})).unwrap()["handle"].clone();
        req(
            &mut s,
            json!({"op":"gate_commit","handle":h,"command":{"verb":"hold","args":{"key":"shift","modifier":true}}}),
        )
        .unwrap();
        let v = req(
            &mut s,
            json!({"op":"gate_check","handle":h,"command":{"verb":"press","args":{"keys":["forwarddelete"]}}}),
        )
        .unwrap();
        assert_eq!(v["verdict"]["action"], "confirm");
    }

    #[test]
    fn gate_check_normalizes_client_reported_held_names() {
        let mut s = State::default();
        let h = req(&mut s, json!({"op":"gate_new","platform":"windows"})).unwrap()["handle"].clone();
        let v = req(
            &mut s,
            json!({"op":"gate_check","handle":h,"held":["ctrl"],"command":{"verb":"press","args":{"keys":["w"]}}}),
        )
        .unwrap();
        assert_eq!(v["verdict"]["action"], "confirm");
        assert_eq!(v["verdict"]["reason"], "quits or closes: control+w");
    }
}
