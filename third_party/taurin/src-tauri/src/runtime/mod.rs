mod app;
pub(crate) mod aspect_keeper;
pub(crate) mod rpg_maker_project;
mod system_diagnostics;

/// mvforge patch: JS of the Node/NW.js compatibility layer, injected as an
/// initialization script before any game script runs.
const NODE_COMPAT_INIT_SCRIPT: &str = include_str!("node_compat.js");

pub use app::run;
