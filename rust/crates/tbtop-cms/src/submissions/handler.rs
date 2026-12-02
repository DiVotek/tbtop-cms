//! The submit route's handler.

use laravel::container::Inject;
use laravel::http::{IntoResponse, Redirect, Request, Response};
use laravel::routing::Params;
use laravel::task;
use laravel::validation::InvalidInput;
use serde_json::{Map, Value};

use super::{SubmitAnswer, SubmitRequest};
use crate::site::Site;

/// `POST /_cms/forms/{locale}/{page}/{block}`. Register it in the host's `web` group (it
/// needs the session for the redirect back with errors) with a throttle, as PHP does:
///
/// ```ignore
/// route.post("/_cms/forms/{locale}/{page}/{block}", tbtop_cms::submissions::submit)
///     .middleware(throttle(10, 1));
/// ```
pub async fn submit(
    site: Inject<Site>,
    Params((locale, page, block)): Params<(String, String, String)>,
    request: Request,
) -> laravel::Result<Response> {
    let input: Map<String, Value> = request.parse()?;
    let now = laravel::now().timestamp().as_second();
    let answer = site.submit(&SubmitRequest { locale, page, block, input }, now).await;
    match answer.map_err(|e| laravel::Error::msg(e.to_string()))? {
        SubmitAnswer::NotFound => laravel::abort!(404),
        SubmitAnswer::Accepted { submission } => {
            if let Some(id) = submission {
                let site = Site::clone(&site);
                task::background(async move {
                    let now = laravel::now().timestamp().as_second();
                    site.deliver_submission(id, now).await.map_err(|e| laravel::Error::msg(e.to_string()))
                })?;
            }
            Ok(Redirect::back().into_response())
        }
        SubmitAnswer::Invalid(errors) => Err(errors.into()),
        SubmitAnswer::Failed { message, .. } => {
            Ok(Redirect::back().with_errors(InvalidInput::new().with("form", message)).into_response())
        }
    }
}
