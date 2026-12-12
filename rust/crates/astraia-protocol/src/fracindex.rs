use crate::error::{ProtocolError, Result};

/// Lexicographically ordered base-62 alphabet (`0-9 < A-Z < a-z`).
pub const BASE62_DIGITS: &[u8; 62] =
    b"0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz";

const SMALL_INTEGER_ZERO: &str = "a0";

/// Returns the canonical initial fractional index key (`"a0"`).
pub fn initial_key() -> &'static str {
    SMALL_INTEGER_ZERO
}

fn digit_index(b: u8) -> Option<usize> {
    match b {
        b'0'..=b'9' => Some((b - b'0') as usize),
        b'A'..=b'Z' => Some((b - b'A') as usize + 10),
        b'a'..=b'z' => Some((b - b'a') as usize + 36),
        _ => None,
    }
}

fn get_integer_length(head: u8) -> Result<usize> {
    match head {
        b'a'..=b'z' => Ok((head - b'a') as usize + 2),
        b'A'..=b'Z' => Ok((b'Z' - head) as usize + 2),
        _ => Err(ProtocolError::InvalidOrderKey(format!(
            "invalid order key head {:?}",
            head as char
        ))),
    }
}

fn validate_order_key(key: &str) -> Result<()> {
    if key.is_empty() {
        return Err(ProtocolError::InvalidOrderKey("empty key".to_owned()));
    }
    let sentinel = format!("A{}", "0".repeat(26));
    if key == sentinel {
        return Err(ProtocolError::InvalidOrderKey(
            "reserved minimum key".to_owned(),
        ));
    }
    let bytes = key.as_bytes();
    let i_len = get_integer_length(bytes[0])?;
    if i_len > bytes.len() {
        return Err(ProtocolError::InvalidOrderKey(format!(
            "truncated integer part in {key:?}"
        )));
    }
    for &b in &bytes[1..] {
        if digit_index(b).is_none() {
            return Err(ProtocolError::InvalidOrderKey(format!(
                "invalid digit {:?} in {key:?}",
                b as char
            )));
        }
    }
    if bytes.len() > i_len && bytes[bytes.len() - 1] == BASE62_DIGITS[0] {
        return Err(ProtocolError::InvalidOrderKey(format!(
            "trailing zero in fractional part of {key:?}"
        )));
    }
    Ok(())
}

fn get_integer_part(key: &str) -> Result<&str> {
    let i_len = get_integer_length(key.as_bytes()[0])?;
    if i_len > key.len() {
        return Err(ProtocolError::InvalidOrderKey(format!(
            "invalid integer length in {key:?}"
        )));
    }
    Ok(&key[..i_len])
}

fn increment_integer(x: &str) -> Result<Option<String>> {
    validate_order_key(x)?;
    let bytes = x.as_bytes();
    let mut head = bytes[0];
    let mut digs = bytes[1..].to_vec();
    let mut carry = true;

    for idx_pos in (0..digs.len()).rev() {
        if !carry {
            break;
        }
        let idx = digit_index(digs[idx_pos]).unwrap();
        let d = idx + 1;
        if d == BASE62_DIGITS.len() {
            digs[idx_pos] = BASE62_DIGITS[0];
        } else {
            digs[idx_pos] = BASE62_DIGITS[d];
            carry = false;
        }
    }

    if !carry {
        let mut out = String::with_capacity(1 + digs.len());
        out.push(head as char);
        out.push_str(std::str::from_utf8(&digs).unwrap());
        return Ok(Some(out));
    }
    if head == b'Z' {
        return Ok(Some(SMALL_INTEGER_ZERO.to_owned()));
    }
    if head == b'z' {
        return Ok(None);
    }
    head += 1;
    if head > b'a' {
        digs.push(BASE62_DIGITS[0]);
    } else {
        digs.pop();
    }
    let mut out = String::with_capacity(1 + digs.len());
    out.push(head as char);
    out.push_str(std::str::from_utf8(&digs).unwrap());
    Ok(Some(out))
}

fn decrement_integer(x: &str) -> Result<Option<String>> {
    validate_order_key(x)?;
    let bytes = x.as_bytes();
    let mut head = bytes[0];
    let mut digs = bytes[1..].to_vec();
    let mut borrow = true;

    for idx_pos in (0..digs.len()).rev() {
        if !borrow {
            break;
        }
        let idx = digit_index(digs[idx_pos]).unwrap();
        if idx == 0 {
            digs[idx_pos] = BASE62_DIGITS[BASE62_DIGITS.len() - 1];
        } else {
            digs[idx_pos] = BASE62_DIGITS[idx - 1];
            borrow = false;
        }
    }

    if !borrow {
        let mut out = String::with_capacity(1 + digs.len());
        out.push(head as char);
        out.push_str(std::str::from_utf8(&digs).unwrap());
        return Ok(Some(out));
    }
    if head == b'a' {
        let mut out = String::with_capacity(2);
        out.push('Z');
        out.push(BASE62_DIGITS[BASE62_DIGITS.len() - 1] as char);
        return Ok(Some(out));
    }
    if head == b'A' {
        return Ok(None);
    }
    head -= 1;
    if head < b'Z' {
        digs.push(BASE62_DIGITS[BASE62_DIGITS.len() - 1]);
    } else {
        digs.pop();
    }
    let mut out = String::with_capacity(1 + digs.len());
    out.push(head as char);
    out.push_str(std::str::from_utf8(&digs).unwrap());
    Ok(Some(out))
}

fn midpoint(a: &str, b: &str) -> String {
    let zero = BASE62_DIGITS[0];
    assert!(b.is_empty() || a < b, "fractional index midpoint invariant violated: a >= b");
    assert!(
        a.is_empty() || a.as_bytes()[a.len() - 1] != zero,
        "fractional index midpoint invariant violated: trailing zero in a"
    );
    assert!(
        b.is_empty() || b.as_bytes()[b.len() - 1] != zero,
        "fractional index midpoint invariant violated: trailing zero in b"
    );

    if !b.is_empty() {
        let ab = a.as_bytes();
        let bb = b.as_bytes();
        let mut n = 0;
        while n < ab.len() && n < bb.len() && ab[n] == bb[n] {
            n += 1;
        }
        if n == ab.len() && n < bb.len() && bb[n] == zero {
            return format!("{}{}{}", &b[..n], zero as char, midpoint("", &b[n + 1..]));
        }
        if n > 0 {
            while n < ab.len() && ab[n] == bb[n] {
                n += 1;
            }
            return format!("{}{}", &b[..n], midpoint(&a[n..], &b[n..]));
        }
    }

    let digit_a = if a.is_empty() {
        0
    } else {
        digit_index(a.as_bytes()[0]).unwrap()
    };
    let digit_b = if b.is_empty() {
        BASE62_DIGITS.len()
    } else {
        digit_index(b.as_bytes()[0]).unwrap()
    };

    if digit_b - digit_a > 1 {
        let mid_digit = (digit_a + digit_b + 1) / 2;
        return (BASE62_DIGITS[mid_digit] as char).to_string();
    }

    if !b.is_empty() && b.len() > 1 {
        return b[..1].to_owned();
    }

    let tail_a = if a.len() > 1 { &a[1..] } else { "" };
    format!("{}{}", BASE62_DIGITS[digit_a] as char, midpoint(tail_a, ""))
}

/// Computes a fractional index key strictly between `prev` and `next`.
/// Either `prev` or `next` (or both) may be empty.
pub fn key_between(prev: &str, next: &str) -> Result<String> {
    if !prev.is_empty() {
        validate_order_key(prev)?;
    }
    if !next.is_empty() {
        validate_order_key(next)?;
    }
    if !prev.is_empty() && !next.is_empty() && prev >= next {
        return Err(ProtocolError::InvalidKeyOrder(format!(
            "{prev:?} >= {next:?}"
        )));
    }

    if prev.is_empty() {
        if next.is_empty() {
            return Ok(SMALL_INTEGER_ZERO.to_owned());
        }
        let ib = get_integer_part(next)?;
        let fb = &next[ib.len()..];
        let min_sentinel = format!("A{}", "0".repeat(26));
        if ib == min_sentinel {
            return Ok(format!("{ib}{}", midpoint("", fb)));
        }
        if ib < next {
            return Ok(ib.to_owned());
        }
        match decrement_integer(ib)? {
            Some(res) => return Ok(res),
            None => {
                return Err(ProtocolError::InvalidOrderKey(
                    "fractional index space underflow".to_owned(),
                ))
            }
        }
    }

    if next.is_empty() {
        let ia = get_integer_part(prev)?;
        let fa = &prev[ia.len()..];
        if let Some(i2) = increment_integer(ia)? {
            return Ok(i2);
        }
        return Ok(format!("{ia}{}", midpoint(fa, "")));
    }

    let ia = get_integer_part(prev)?;
    let fa = &prev[ia.len()..];
    let ib = get_integer_part(next)?;
    let fb = &next[ib.len()..];

    if ia == ib {
        return Ok(format!("{ia}{}", midpoint(fa, fb)));
    }
    let i2 = increment_integer(ia)?.ok_or_else(|| {
        ProtocolError::InvalidOrderKey("integer overflow".to_owned())
    })?;
    if i2.as_str() < next {
        return Ok(i2);
    }
    Ok(format!("{ia}{}", midpoint(fa, "")))
}

/// Generates `n` evenly spaced fractional index keys strictly between `prev` and `next`.
pub fn keys_between(prev: &str, next: &str, n: isize) -> Result<Vec<String>> {
    if n < 0 {
        return Err(ProtocolError::NegativeKeyCount);
    }
    if n == 0 {
        return Ok(Vec::new());
    }
    if n == 1 {
        return Ok(vec![key_between(prev, next)?]);
    }
    let n_usize = n as usize;
    if next.is_empty() {
        let mut res = Vec::with_capacity(n_usize);
        let mut cur = prev.to_owned();
        for _ in 0..n_usize {
            let k = key_between(&cur, "")?;
            cur = k.clone();
            res.push(k);
        }
        return Ok(res);
    }
    if prev.is_empty() {
        let mut rev = Vec::with_capacity(n_usize);
        let mut cur = next.to_owned();
        for _ in 0..n_usize {
            let k = key_between("", &cur)?;
            cur = k.clone();
            rev.push(k);
        }
        rev.reverse();
        return Ok(rev);
    }

    let mid_idx = n / 2;
    let mid = key_between(prev, next)?;
    let mut left = keys_between(prev, &mid, mid_idx)?;
    let mut right = keys_between(&mid, next, n - mid_idx - 1)?;
    left.push(mid);
    left.append(&mut right);
    Ok(left)
}
