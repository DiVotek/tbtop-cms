//! API tokens over the `personal_access_tokens` table, as Laravel Sanctum keeps them: the
//! bearer is `{id}|{plain}` and the row holds the sha256 of the plain part, so a token the
//! PHP cms issued works here and the other way round.

use sha2::{Digest, Sha256};

use super::scope::TokenScope;
use crate::site::{Site, SiteError};
use crate::store::ApiTokenRow;

/// A token that checked out: its row and what it may reach.
#[derive(Clone, Debug)]
pub struct ApiToken {
    pub row: ApiTokenRow,
    pub scope: TokenScope,
}

fn sha256(text: &str) -> String {
    format!("{:x}", Sha256::digest(text.as_bytes()))
}

/// Compares without stopping at the first difference.
fn same(a: &str, b: &str) -> bool {
    a.len() == b.len() && a.bytes().zip(b.bytes()).fold(0u8, |acc, (x, y)| acc | (x ^ y)) == 0
}

impl Site {
    /// The token a bearer names, if it exists, matches and has not expired. Stamps its
    /// `last_used_at`.
    pub async fn api_token(&self, bearer: &str, now: i64) -> Result<Option<ApiToken>, SiteError> {
        let Some((id, plain)) = bearer.split_once('|') else { return Ok(None) };
        let Ok(id) = id.parse::<i64>() else { return Ok(None) };
        let Some(row) = self.store.api_token(id).await? else { return Ok(None) };
        if !same(&row.token, &sha256(plain)) || row.expires_at.is_some_and(|at| at <= now) {
            return Ok(None);
        }
        self.store.touch_api_token(id, now).await?;
        let mut scope = TokenScope::from_abilities(&row.abilities);
        scope.load_trees(self.store.as_ref()).await?;
        Ok(Some(ApiToken { row, scope }))
    }

    /// Issues a token named `name` that reaches `scope`; returns the bearer, shown once.
    pub async fn issue_api_token(
        &self,
        name: &str,
        scope: &TokenScope,
        expires_at: Option<i64>,
        now: i64,
    ) -> Result<String, SiteError> {
        let plain = laravel::str::random(40);
        let row = ApiTokenRow {
            name: name.into(),
            token: sha256(&plain),
            abilities: scope.abilities(),
            expires_at,
            ..ApiTokenRow::default()
        };
        let id = self.store.insert_api_token(&row, now).await?;
        Ok(format!("{id}|{plain}"))
    }
}

#[cfg(test)]
mod tests {
    use super::sha256;

    #[test]
    fn hashes_as_sanctum_stores_it() {
        assert_eq!(sha256("golden-token"), "3d4ee2c2c5688ef85fd7e49d2e45fa8c1a2df490ae0b9e0a119fa9c9e33ba55f");
    }
}
