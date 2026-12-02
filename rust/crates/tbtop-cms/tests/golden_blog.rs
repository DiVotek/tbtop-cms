//! Replays the PHP golden `blog` scenario: a home page, a category with articles (live,
//! noindex, draft, scheduled), a redirect and the site files (sitemap, robots, llms.txt,
//! markdown twins). Known differences: see `golden/mod.rs`; the home page renders its Hero
//! only (the `ContactForm` block is forms, not ported yet).

mod golden;

use golden::{replay as replay_in, site as site_in};
use tbtop_cms::site::{Answer, SiteRequest};

async fn replay(case: &str) {
    replay_in("blog", case).await;
}

#[tokio::test]
async fn category() {
    replay("category-en").await;
}

#[tokio::test]
async fn article_en() {
    replay("article-en").await;
}

#[tokio::test]
async fn article_uk() {
    replay("article-uk").await;
}

#[tokio::test]
async fn article_noindex() {
    replay("article-noindex-en").await;
}

#[tokio::test]
async fn home_en() {
    replay("home-en").await;
}

#[tokio::test]
async fn home_uk() {
    replay("home-uk").await;
}

#[tokio::test]
async fn draft_404() {
    replay("draft-404").await;
}

#[tokio::test]
async fn scheduled_404() {
    replay("scheduled-404").await;
}

#[tokio::test]
async fn missing_404() {
    replay("missing-404").await;
}

#[tokio::test]
async fn redirect() {
    replay("redirect").await;
}

#[tokio::test]
async fn robots() {
    replay("robots").await;
}

#[tokio::test]
async fn sitemap_index() {
    replay("sitemap").await;
}

#[tokio::test]
async fn sitemap_chunk() {
    replay("sitemap-1").await;
}

#[tokio::test]
async fn llms_txt() {
    replay("llms").await;
}

#[tokio::test]
async fn article_md_suffix() {
    replay("article-en-md").await;
}

#[tokio::test]
async fn article_md_accept() {
    replay("article-en-accept-md").await;
}

#[tokio::test]
async fn home_md() {
    replay("home-md").await;
}

/// Not captured by PHP: the category twin lists its live articles (a draft and a
/// scheduled one are left out, the noindex one too).
#[tokio::test]
async fn category_md_lists_children() {
    let (site, now) = site_in("blog");
    let Answer::Text(text) = site.answer(&SiteRequest::get("/blog.md"), now).await.unwrap() else {
        panic!("not markdown");
    };
    let section = text.body.split("## In this section\n\n").nth(1).expect("children section");
    let list: Vec<&str> = section.lines().take_while(|l| l.starts_with("- ")).collect();
    assert_eq!(list, ["- [First post](http://localhost/blog/first-post.md): The story of how Acme started"]);
}
