// initwait.qnt — who waits for a package another goroutine initializes.
//
// lazypkg.qnt models one goroutine driving a cascade. This model adds the
// goroutines: a root goroutine g1, a second one g2, and a child that the
// initializer of a package starts and joins. Packages only become visible
// through touches, so any goroutine may touch any package at any time;
// that covers values handed over through a registry, which reach a package
// the toucher does not import.
//
// Package a imports b. The rules for a touch of a package in progress:
//   owner  only the goroutine running the initializer passes
//   scope  goroutines started by the initializer pass as well
//   cycle  scope, and a wait that would close a cycle passes too
//   order  cycle, and b's initializer does not wait for a: Go runs it
//          before a's, so it cannot expect a to be ready
//   handed order, and when no goroutine can run, one that an initializer
//          gave work to stops waiting and takes part in that initializer
//
// "cycle" already avoids deadlocks, but which side passes depends on who
// comes last, and a may then find b's variables unbound although it imports
// b. Under "order" that never happens (importerWaits). Its cycle rule remains
// for import cycles and for imports that are not loaded yet, which the model
// leaves out.
//
// An initializer can also give work to a goroutine that ran before it, by a
// channel, and wait for the result (action hand). Nothing tells such a
// goroutine apart from others until everything stands still. "order" hangs
// there (noDeadlock); the implementation is "handed".
//
// Simplifications: indexing and failures are left out (lazypkg.qnt has
// them), and a touch from a child of p's initializer counts as part of p.
// The implementation notices most work at the call already, because the code
// it runs belongs to the package; the model always waits first.
//
// Run (see spec/README.md):
//   quint run spec/initwait.qnt --main=handed --invariant=allInvariants
//   quint run spec/initwait.qnt --main=owner --invariant=noWaitCycle   # violated
//   quint run spec/initwait.qnt --main=scope --invariant=noWaitCycle   # violated
//   quint run spec/initwait.qnt --main=cycle --invariant=importerWaits # violated
//   quint run spec/initwait.qnt --main=order --invariant=noDeadlock    # violated
module initwait {
  const SCOPE: bool // a child inherits the packages being initialized
  const CYCLE: bool // a wait that closes a cycle is not entered
  const ORDER: bool // b's initializer passes a, which imports b
  const HAND: bool // initializers give work to goroutines outside
  const RELEASE: bool // such a goroutine stops waiting when all stand still

  pure val pkgs = Set("a", "b")
  pure val gs = Set("g1", "g2", "child")
  pure val NONE = "none"

  // "indexed", "initializing" or "ready"
  var stage: str -> str
  // the goroutine running p's initializer, NONE before it starts
  var owner: str -> str
  // packages whose initializer g is running, innermost first
  var frames: str -> List[str]
  // packages g is part of: its frames and what it inherited
  var scope: str -> Set[str]
  // the package g waits for, or NONE
  var waits: str -> str
  // the goroutine that started the child and joins it, NONE when idle
  var parent: str
  // the goroutine working for an initializer it is no part of, and the one
  // that gave it the work and waits for the result; NONE when idle
  var worker: str
  var client: str
  // ghost: a touch passed p in progress from outside p's scope for no
  // reason: waiting would not have closed a cycle, nor gone against imports
  var leaked: bool
  // ghost: how often a touch of p passed from outside p's scope
  var outsidePasses: str -> int

  action init = all {
    stage' = pkgs.mapBy(p => "indexed"),
    owner' = pkgs.mapBy(p => NONE),
    frames' = gs.mapBy(g => List()),
    scope' = gs.mapBy(g => Set()),
    waits' = gs.mapBy(g => NONE),
    parent' = NONE,
    worker' = NONE,
    client' = NONE,
    leaked' = false,
    outsidePasses' = pkgs.mapBy(p => 0),
  }

  def joins(g) = parent == g or client == g
  def running(g) = and {
    waits.get(g) == NONE,
    not(joins(g)),
    g != "child" or parent != NONE,
  }
  val stuck = not(gs.exists(g => running(g)))

  // p depends on q when a goroutine in p's scope waits for q
  def dependsOn(p, q) =
    gs.exists(g => p.in(scope.get(g)) and waits.get(g) == q)
  // two packages: a path has at most one intermediate step
  def reaches(p, q) = or {
    p == q,
    dependsOn(p, q),
    pkgs.exists(r => dependsOn(p, r) and dependsOn(r, q)),
  }
  def closesCycle(g, p) = scope.get(g).exists(q => reaches(p, q))

  def againstImports(g, p) = p == "a" and "b".in(scope.get(g))

  def passes(g, p) = or {
    owner.get(p) == g,
    SCOPE and p.in(scope.get(g)),
    CYCLE and closesCycle(g, p),
    ORDER and againstImports(g, p),
  }

  action touch(g, p) = all {
    running(g),
    parent' = parent,
    worker' = worker,
    client' = client,
    any {
      // the first touch runs the initializer
      all {
        stage.get(p) == "indexed",
        // work given by b's initializer comes from code that Go runs before
        // a: it can reach a only once a has registered something
        not(g == worker and p == "a" and "b".in(scope.get(client))),
        stage' = stage.set(p, "initializing"),
        owner' = owner.set(p, g),
        frames' = frames.set(g, List(p).concat(frames.get(g))),
        scope' = scope.set(g, scope.get(g).union(Set(p))),
        waits' = waits,
        leaked' = leaked,
        outsidePasses' = outsidePasses,
      },
      // in progress and allowed to pass: g sees the partial state
      all {
        stage.get(p) == "initializing",
        passes(g, p),
        stage' = stage,
        owner' = owner,
        frames' = frames,
        scope' = scope,
        waits' = waits,
        leaked' = (leaked or
          (not(p.in(scope.get(g))) and not(closesCycle(g, p)) and not(againstImports(g, p)))),
        outsidePasses' =
          if (p.in(scope.get(g))) outsidePasses
          else outsidePasses.set(p, outsidePasses.get(p) + 1),
      },
      // in progress: wait for the end of the initializer
      all {
        stage.get(p) == "initializing",
        not(passes(g, p)),
        stage' = stage,
        owner' = owner,
        frames' = frames,
        scope' = scope,
        waits' = waits.set(g, p),
        leaked' = leaked,
        outsidePasses' = outsidePasses,
      },
    },
  }

  // g's innermost initializer finishes and wakes everyone waiting for it
  action complete(g) = all {
    running(g),
    frames.get(g).length() > 0,
    val p = frames.get(g).head()
    all {
      stage' = stage.set(p, "ready"),
      frames' = frames.set(g, frames.get(g).tail()),
      scope' = scope.set(g, scope.get(g).exclude(Set(p))),
      waits' = gs.mapBy(h => if (waits.get(h) == p) NONE else waits.get(h)),
    },
    owner' = owner,
    parent' = parent,
    worker' = worker,
    client' = client,
    leaked' = leaked,
    outsidePasses' = outsidePasses,
  }

  // an initializer starts a goroutine and joins it. The child is part of
  // the same initializers whatever the rule: the scope is what the model
  // knows, SCOPE is whether the implementation passes it on.
  action spawn(g) = all {
    g != "child",
    running(g),
    parent == NONE,
    frames.get(g).length() > 0,
    parent' = g,
    worker' = worker,
    client' = client,
    scope' = scope.set("child", scope.get(g)),
    stage' = stage,
    owner' = owner,
    frames' = frames,
    waits' = waits,
    leaked' = leaked,
    outsidePasses' = outsidePasses,
  }

  action childDone = all {
    running("child"),
    frames.get("child") == List(),
    parent' = NONE,
    worker' = worker,
    client' = client,
    scope' = scope.set("child", Set()),
    stage' = stage,
    owner' = owner,
    frames' = frames,
    waits' = waits,
    leaked' = leaked,
    outsidePasses' = outsidePasses,
  }

  // an initializer gives work to a goroutine that is no part of any and
  // waits for the result
  action hand(g, h) = all {
    HAND,
    worker == NONE,
    g != h,
    h != "child",
    running(g),
    running(h),
    frames.get(g).length() > 0,
    scope.get(h) == Set(),
    worker' = h,
    client' = g,
    stage' = stage,
    owner' = owner,
    frames' = frames,
    scope' = scope,
    waits' = waits,
    parent' = parent,
    leaked' = leaked,
    outsidePasses' = outsidePasses,
  }

  action workDone = all {
    worker != NONE,
    running(worker),
    frames.get(worker) == List(),
    worker' = NONE,
    client' = NONE,
    scope' = scope.set(worker, Set()),
    stage' = stage,
    owner' = owner,
    frames' = frames,
    waits' = waits,
    parent' = parent,
    leaked' = leaked,
    outsidePasses' = outsidePasses,
  }

  // nothing runs any more: the worker goes on as part of the initializer
  val releasable = and {
    RELEASE,
    stuck,
    worker != NONE,
    waits.get(worker) != NONE,
  }
  action release = all {
    releasable,
    scope' = scope.set(worker, scope.get(worker).union(Set(waits.get(worker)))),
    waits' = waits.set(worker, NONE),
    worker' = worker,
    client' = client,
    stage' = stage,
    owner' = owner,
    frames' = frames,
    parent' = parent,
    leaked' = leaked,
    outsidePasses' = outsidePasses,
  }

  // everything is initialized: idle forever
  action settle = all {
    pkgs.forall(p => stage.get(p) == "ready"),
    parent == NONE,
    worker == NONE,
    worker' = worker,
    client' = client,
    stage' = stage,
    owner' = owner,
    frames' = frames,
    scope' = scope,
    waits' = waits,
    parent' = parent,
    leaked' = leaked,
    outsidePasses' = outsidePasses,
  }

  action step = any {
    nondet g = gs.oneOf()
    nondet p = pkgs.oneOf()
    touch(g, p),
    nondet g = gs.oneOf()
    complete(g),
    nondet g = gs.oneOf()
    spawn(g),
    childDone,
    nondet g = gs.oneOf()
    nondet h = gs.oneOf()
    hand(g, h),
    workDone,
    release,
    settle,
  }

  // ---- properties ----------------------------------------------------
  // the goroutine g cannot continue without, NONE when g can run; without
  // HAND only
  def blocker(g) =
    if (waits.get(g) != NONE) owner.get(waits.get(g))
    else if (parent == g) "child"
    else NONE
  def follow(g) = if (g == NONE) NONE else blocker(g)
  val noWaitCycle = gs.forall(g => and {
    blocker(g) != g,
    follow(blocker(g)) != g,
    follow(follow(blocker(g))) != g,
  })
  val noDeadlock = stuck implies releasable
  val noLeak = not(leaked)
  val allInvariants = noDeadlock and noLeak and importerWaits

  // a, or anyone but b's initializer, always finds b ready
  val importerWaits = outsidePasses.get("b") == 0

  // violated on purpose: the trace shows b passing a
  val noOutsidePassYet = outsidePasses.get("a") == 0
}

module owner {
  import initwait(SCOPE = false, CYCLE = false, ORDER = false, HAND = false, RELEASE = false).*
}
module scope {
  import initwait(SCOPE = true, CYCLE = false, ORDER = false, HAND = false, RELEASE = false).*
}
module cycle {
  import initwait(SCOPE = true, CYCLE = true, ORDER = false, HAND = false, RELEASE = false).*
}
module order {
  import initwait(SCOPE = true, CYCLE = true, ORDER = true, HAND = true, RELEASE = false).*
}
module handed {
  import initwait(SCOPE = true, CYCLE = true, ORDER = true, HAND = true, RELEASE = true).*
}
