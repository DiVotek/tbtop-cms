//! The one route handler: every API answer is JSON, errors included.

use laravel::container::Inject;
use laravel::http::{IntoResponse, Json, NoContent, Request, Response};
use laravel::routing::Params;
use serde_json::{Map, Value};

use super::ApiRequest;
use crate::site::Site;

/// `ANY /api/cms/v1/{*path}`; see the [module docs](super) for the routes.
pub async fn handle(site: Inject<Site>, Params(path): Params<String>, request: Request) -> laravel::Result<Response> {
    let mut input = query(request.uri().query().unwrap_or(""));
    let body: Map<String, Value> = request.parse()?;
    input.extend(body);
    let api = ApiRequest {
        method: request.method().as_str().to_string(),
        path,
        bearer: request.bearer_token().map(str::to_string),
        input,
    };
    let now = laravel::now().timestamp().as_second();
    let answer = site.api(&api, now).await.map_err(|e| laravel::Error::msg(e.to_string()))?;
    Ok(match answer.body {
        None => NoContent.into_response(),
        Some(body) => Json(body).into_response().with_status(answer.status),
    })
}

/// The query string's pairs (`?type=article&per_page=10`), decoded; the body wins a clash.
fn query(text: &str) -> Map<String, Value> {
    text.split('&')
        .filter(|pair| !pair.is_empty())
        .map(|pair| {
            let (key, value) = pair.split_once('=').unwrap_or((pair, ""));
            (decode(key), Value::String(decode(value)))
        })
        .collect()
}

fn decode(text: &str) -> String {
    let bytes = text.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        match bytes[i] {
            b'+' => out.push(b' '),
            b'%' if i + 2 < bytes.len() => {
                match u8::from_str_radix(std::str::from_utf8(&bytes[i + 1..i + 3]).unwrap_or(""), 16) {
                    Ok(byte) => {
                        out.push(byte);
                        i += 2;
                    }
                    Err(_) => out.push(b'%'),
                }
            }
            byte => out.push(byte),
        }
        i += 1;
    }
    String::from_utf8_lossy(&out).into_owned()
}

#[cfg(test)]
mod tests {
    #[test]
    fn decodes_the_query() {
        let query = super::query("type=article&q=a+b%2Fc&bad=%zz&end=%4");
        assert_eq!(query["type"], "article");
        assert_eq!(query["q"], "a b/c");
        assert_eq!(query["bad"], "%zz");
        assert_eq!(query["end"], "%4");
    }
}
