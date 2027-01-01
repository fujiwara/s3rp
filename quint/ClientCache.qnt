// The cache of backend clients (Gateway.backendClient in s3gw/gateway.go),
// for one backend: requests that miss it build a client each, at once, and
// the cache evicts as it likes.
//
// A client carries what is kept per backend — its connection pool, its
// circuit breaker — so two requests must not go on with two clients where
// one was in the cache. There is no table behind this one: the state is
// the cache's entry.
module ClientCache {
  // concurrent requests for the backend
  pure val Requests = Set("r1", "r2", "r3")
  // clients built in all, numbered from 1 in the order they are built
  pure val MaxClients = 3
  // no client
  pure val None = 0

  // the client in the cache, or None
  var cached: int
  // each request: "idle", "building", "built" or "done"
  var pc: str -> str
  // the client it built
  var mine: str -> int
  // the client it goes on with
  var got: str -> int
  // clients built so far
  var built: int

  action init = all {
    cached' = None,
    pc' = Requests.mapBy(_ => "idle"),
    mine' = Requests.mapBy(_ => None),
    got' = Requests.mapBy(_ => None),
    built' = 0,
  }

  // clients.Get
  action Look(r) = all {
    pc.get(r) == "idle",
    if (cached != None) all {
      got' = got.set(r, cached),
      pc' = pc.set(r, "done"),
    } else all {
      pc' = pc.set(r, "building"),
      got' = got,
    },
    cached' = cached, mine' = mine, built' = built,
  }

  // newBackendClient, outside any lock; it may fail.
  action Build(r, ok) = all {
    pc.get(r) == "building",
    if (ok) all {
      built < MaxClients,
      built' = built + 1,
      mine' = mine.set(r, built + 1),
      pc' = pc.set(r, "built"),
    } else all {
      pc' = pc.set(r, "done"),
      mine' = mine, built' = built,
    },
    cached' = cached, got' = got,
  }

  // clients.PeekOrAdd: the client another request added in the meantime is
  // the one to use, and the one just built is dropped.
  action Add(r) = all {
    pc.get(r) == "built",

    if (cached != None) all {
      //goint:mutant a client built beside a cached one takes its place
      //@breaks CachedIsNotReplaced
      //@- = cached
      //@+ = mine.get(r)
      cached' = cached,

      //goint:mutant a request goes on with the client it built beside a cached one
      //@breaks OneClientPerBackend
      //@- cached
      //@+ mine.get(r)
      got' = got.set(r, cached),
    } else all {
      cached' = mine.get(r),
      got' = got.set(r, mine.get(r)),
    },
    pc' = pc.set(r, "done"),
    mine' = mine, built' = built,
  }

  action Evict = all {
    cached != None,
    cached' = None,
    pc' = pc, mine' = mine, got' = got, built' = built,
  }

  action Again(r) = all {
    pc.get(r) == "done",
    pc' = pc.set(r, "idle"),
    mine' = mine.set(r, None),
    got' = got.set(r, None),
    cached' = cached, built' = built,
  }

  action step = any {
    Evict,
    nondet r = Requests.oneOf()
    nondet ok = Set(true, false).oneOf()
    any { Look(r), Build(r, ok), Add(r), Again(r) },
  }

  val vars = (cached, pc, mine, got, built)

  // A request goes on with the client that is in the cache as it does: never
  // with one it built beside a cached one.
  temporal OneClientPerBackend = always(Requests.forall(r =>
    next(got).get(r) != got.get(r) and next(got).get(r) != None implies next(cached) == next(got).get(r)).orKeep(vars))

  // A cached client is evicted, never replaced: the one a request built
  // beside it is dropped.
  temporal CachedIsNotReplaced = always((cached != None implies Set(cached, None).contains(next(cached))).orKeep(vars))
}
