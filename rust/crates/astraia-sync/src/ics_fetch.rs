use std::time::Duration;

use astraia_engine::{ics::parse_ics, Engine};

use crate::error::Result;
use crate::syncer::decode_ureq_error;

/// Fetches a subscription's ICS feed (normalizing `webcal://` -> `https://`)
/// and updates `subscription_events_cache` across `[now-5y, now+5y)`.
pub fn refresh_subscription_with_agent(
    engine: &Engine,
    sub_id: &str,
    agent: &ureq::Agent,
) -> Result<()> {
    let sub = engine.get_calendar_subscription(sub_id)?;
    if !sub.enabled || sub.deleted {
        return Ok(());
    }
    let feed_url = if let Some(rest) = sub.url.strip_prefix("webcal://") {
        format!("https://{rest}")
    } else {
        sub.url
    };
    let resp = match agent.get(&feed_url).call() {
        Ok(r) => r,
        Err(err) => return Err(decode_ureq_error(err)),
    };
    let body = resp.into_string()?;
    let now = engine.now();
    let events = parse_ics(&body, sub_id, None, None, now)?;
    engine.replace_subscription_cache(sub_id, &events)?;
    Ok(())
}

pub fn refresh_subscription(engine: &Engine, sub_id: &str) -> Result<()> {
    let agent = ureq::AgentBuilder::new()
        .timeout(Duration::from_secs(30))
        .build();
    refresh_subscription_with_agent(engine, sub_id, &agent)
}
