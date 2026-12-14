//! SVG to PNG for the cms's generated OG images. The host (Go, through
//! wazero) copies bytes in with `alloc`, hands fonts over with `add_font`
//! before the first `render`, and reads the PNG at `out_ptr` / `render`'s
//! length. Images load from data: URIs only: no file or network access.

use std::cell::RefCell;
use std::sync::Arc;

use resvg::{tiny_skia, usvg};

thread_local! {
    static FONTS: RefCell<Vec<Vec<u8>>> = const { RefCell::new(Vec::new()) };
    static DB: RefCell<Option<Arc<usvg::fontdb::Database>>> = const { RefCell::new(None) };
    static OUT: RefCell<Vec<u8>> = const { RefCell::new(Vec::new()) };
}

/// alloc reserves len bytes the host writes into; `add_font` and `render`
/// take them back.
#[no_mangle]
pub extern "C" fn alloc(len: usize) -> *mut u8 {
    let mut v = Vec::<u8>::with_capacity(len);
    let p = v.as_mut_ptr();
    std::mem::forget(v);
    p
}

/// add_font keeps a font file the host wrote at p (from `alloc`).
///
/// # Safety
/// p must come from `alloc(len)` and hold len written bytes.
#[no_mangle]
pub unsafe extern "C" fn add_font(p: *mut u8, len: usize) {
    let data = Vec::from_raw_parts(p, len, len);
    FONTS.with(|f| f.borrow_mut().push(data));
}

fn fontdb() -> Arc<usvg::fontdb::Database> {
    DB.with(|db| {
        db.borrow_mut()
            .get_or_insert_with(|| {
                let mut out = usvg::fontdb::Database::new();
                FONTS.with(|f| {
                    for data in f.borrow_mut().drain(..) {
                        out.load_font_data(data);
                    }
                });
                let first = out
                    .faces()
                    .next()
                    .and_then(|face| face.families.first().map(|(family, _)| family.clone()));
                if let Some(family) = first {
                    out.set_sans_serif_family(family);
                }
                Arc::new(out)
            })
            .clone()
    })
}

/// render rasterises the SVG the host wrote at p at its own width and height
/// and returns the PNG's length (0 on failure); the PNG is at `out_ptr`.
///
/// # Safety
/// p must come from `alloc(len)` and hold len written bytes.
#[no_mangle]
pub unsafe extern "C" fn render(p: *mut u8, len: usize) -> usize {
    let data = Vec::from_raw_parts(p, len, len);
    let mut opt = usvg::Options::default();
    opt.fontdb = fontdb();
    opt.font_family = "sans-serif".to_string();
    opt.image_href_resolver = usvg::ImageHrefResolver {
        resolve_data: usvg::ImageHrefResolver::default_data_resolver(),
        resolve_string: Box::new(|_, _| None),
    };
    let Ok(tree) = usvg::Tree::from_data(&data, &opt) else {
        return 0;
    };
    let size = tree.size().to_int_size();
    let Some(mut pixmap) = tiny_skia::Pixmap::new(size.width(), size.height()) else {
        return 0;
    };
    resvg::render(&tree, tiny_skia::Transform::default(), &mut pixmap.as_mut());
    match pixmap.encode_png() {
        Ok(png) => OUT.with(|o| {
            *o.borrow_mut() = png;
            o.borrow().len()
        }),
        Err(_) => 0,
    }
}

/// out_ptr is where the last `render` left its PNG.
#[no_mangle]
pub extern "C" fn out_ptr() -> *const u8 {
    OUT.with(|o| o.borrow().as_ptr())
}
