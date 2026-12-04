//! One keyed loader: a cache plus the batch that is collecting keys right now.

use std::collections::HashMap;
use std::future::Future;
use std::hash::Hash;
use std::pin::Pin;
use std::sync::{Arc, Mutex};
use std::task::{Context, Poll};

use futures::FutureExt;
use futures::channel::oneshot;
use futures::future::Shared;

use crate::BoxFuture;
use crate::store::StoreError;

type Fetched<K, V> = Arc<Result<HashMap<K, V>, String>>;
type Fetch<K, V> = Box<dyn Fn(Vec<K>) -> BoxFuture<'static, Result<HashMap<K, V>, StoreError>> + Send + Sync>;

/// Loads values by key, one store call per batch of keys asked for in the same turn.
pub struct Loader<K, V> {
    fetch: Fetch<K, V>,
    state: Mutex<State<K, V>>,
}

struct State<K, V> {
    /// Every key fetched so far; `None` = not found.
    done: HashMap<K, Option<V>>,
    /// The batch still taking keys.
    open: Option<Batch<K, V>>,
}

/// The keys a batch collected and where its result arrives. Only the key that opened the
/// batch drives the fetch: a waiter polling the result must not start it early.
struct Batch<K, V> {
    keys: Vec<K>,
    result: Shared<oneshot::Receiver<Fetched<K, V>>>,
}

impl<K, V> Loader<K, V>
where
    K: Clone + Eq + Hash + Send + Sync + 'static,
    V: Clone + Send + Sync + 'static,
{
    /// A loader over `fetch`: keys → the values found (missing keys are absent).
    pub fn new<F, Fut>(fetch: F) -> Arc<Self>
    where
        F: Fn(Vec<K>) -> Fut + Send + Sync + 'static,
        Fut: Future<Output = Result<HashMap<K, V>, StoreError>> + Send + 'static,
    {
        Arc::new(Self {
            fetch: Box::new(move |keys| Box::pin(fetch(keys))),
            state: Mutex::new(State { done: HashMap::new(), open: None }),
        })
    }

    /// The value under `key`, fetched together with every key asked for in this turn.
    pub async fn load(&self, key: K) -> Result<Option<V>, StoreError> {
        match self.join(&key) {
            Joined::Done(found) => Ok(found),
            Joined::Opened(sender) => Self::read(&self.run(sender).await, &key),
            Joined::Waiting(result) => match result.await {
                Ok(fetched) => Self::read(&fetched, &key),
                Err(_) => Err(StoreError("the batch was dropped before it ran".into())),
            },
        }
    }

    /// Adds `key` to the open batch, opening one when there is none.
    fn join(&self, key: &K) -> Joined<K, V> {
        let mut state = self.state.lock().expect("loader lock");
        if let Some(found) = state.done.get(key) {
            return Joined::Done(found.clone());
        }
        if let Some(batch) = state.open.as_mut() {
            batch.keys.push(key.clone());
            return Joined::Waiting(batch.result.clone());
        }
        let (sender, receiver) = oneshot::channel();
        state.open = Some(Batch { keys: vec![key.clone()], result: receiver.shared() });
        Joined::Opened(sender)
    }

    fn read(fetched: &Fetched<K, V>, key: &K) -> Result<Option<V>, StoreError> {
        match &**fetched {
            Ok(found) => Ok(found.get(key).cloned()),
            Err(e) => Err(StoreError(e.clone())),
        }
    }

    /// Waits one turn so sibling futures add their keys, closes the batch, fetches it and
    /// hands the result to the waiters.
    async fn run(&self, sender: oneshot::Sender<Fetched<K, V>>) -> Fetched<K, V> {
        YieldOnce(false).await;
        let mut keys = {
            let mut state = self.state.lock().expect("loader lock");
            state.open.take().map(|b| b.keys).unwrap_or_default()
        };
        let mut seen = std::collections::HashSet::new();
        keys.retain(|k| seen.insert(k.clone()));
        let fetched = (self.fetch)(keys.clone()).await;
        if let Ok(found) = &fetched {
            let mut state = self.state.lock().expect("loader lock");
            for key in keys {
                let value = found.get(&key).cloned();
                state.done.insert(key, value);
            }
        }
        let fetched = Arc::new(fetched.map_err(|e| e.0));
        let _ = sender.send(fetched.clone());
        fetched
    }
}

enum Joined<K, V> {
    /// Fetched before.
    Done(Option<V>),
    /// This key opened the batch and runs it.
    Opened(oneshot::Sender<Fetched<K, V>>),
    /// Another key runs the batch; its result arrives here.
    Waiting(Shared<oneshot::Receiver<Fetched<K, V>>>),
}

/// Pending once, then ready: lets the other futures of a `join_all` run first.
struct YieldOnce(bool);

impl Future for YieldOnce {
    type Output = ();

    fn poll(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<()> {
        if self.0 {
            return Poll::Ready(());
        }
        self.0 = true;
        cx.waker().wake_by_ref();
        Poll::Pending
    }
}
