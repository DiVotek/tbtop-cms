//! Replays the PHP golden `closed` scenario: the site-wide indexing switch
//! (`seo.indexing_enabled`) is off while markdown twins and llms.txt are on. Every page is
//! noindex, robots.txt disallows all, and the sitemap, llms.txt and twins are 404s.

mod golden;

async fn replay(case: &str) {
    golden::replay("closed", case).await;
}

#[tokio::test]
async fn home_is_noindex() {
    replay("home").await;
}

#[tokio::test]
async fn page_is_noindex() {
    replay("about").await;
}

#[tokio::test]
async fn markdown_twin_is_gone() {
    replay("about-md").await;
}

#[tokio::test]
async fn robots_disallows_all() {
    replay("robots").await;
}

#[tokio::test]
async fn sitemap_is_gone() {
    replay("sitemap").await;
}

#[tokio::test]
async fn llms_txt_is_gone() {
    replay("llms").await;
}
