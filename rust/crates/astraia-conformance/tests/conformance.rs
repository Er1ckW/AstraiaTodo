use std::path::Path;

use astraia_conformance::{e2e::run_all_e2e, vectors::run_all_vectors};

#[test]
fn all_protocol_v1_golden_vectors_pass() {
    let vectors_dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("../../../conformance/vectors");
    let results = run_all_vectors(&vectors_dir).expect("all 7 conformance vectors pass");
    assert_eq!(results.len(), 7);
    for r in results {
        assert!(r.passed, "vector {} failed: {:?}", r.name, r.err);
    }
}

#[test]
fn all_black_box_e2e_fault_scenarios_pass() {
    let results = run_all_e2e().expect("all 4 black-box E2E fault scenarios pass");
    assert_eq!(results.len(), 4);
    for r in results {
        assert!(r.passed, "scenario {} failed: {:?}", r.name, r.err);
    }
}
