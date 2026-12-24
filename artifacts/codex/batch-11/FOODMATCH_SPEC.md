# Independent FoodMatch source review and specification

Date: 2026-12-24  
Research checkout: `C:\Users\kumar\Downloads\XOXO\_codex11_foodmatch` (shallow checkout, latest commit inspected locally)  
References: [FoodMatch repository](https://github.com/idea-iitd/FoodMatch), [paper](https://arxiv.org/abs/2008.12905)

The checkout contains C++ implementations under `Swiggy/include/` and
`GrubHub/include/`, including `vehicle_assignment.cpp`, `mdrp_assignment.cpp`,
`routeplan.cpp`, `hungarian.cpp`, and `dsu.cpp`. No `LICENSE` file was present
in the checkout. The source was read for algorithm identification only; no
source was copied or translated into Tomato Live.

## Source-level observations

- `vehicle_assignment.cpp` builds an order graph. For each order pair it
  enumerates legal pickup/dropoff interleavings and keeps the least route
  extra-delivery-time plan. The best-first variant expands the road graph with
  a priority queue, a vehicle exploration bound, and a distance bound. The
  angular variant adds a normalized angular heuristic weighted by a heuristic
  multiplier.
- The same file uses disjoint-set union hierarchical clustering. It repeatedly
  chooses the cheapest currently legal cluster edge, rejects a merge above a
  merge-cost limit or batch-size limit, and recomputes neighboring cluster
  costs after a merge.
- `vehicle_assignment.cpp` constructs a vehicle-to-order-pack matrix from
  route feasibility and extra-delivery cost, then calls a Hungarian linear
  assignment implementation. Unreachable, capacity-violating and over-limit
  plans are represented as forbidden/high-cost entries.
- `mdrp_assignment.cpp` is a separate batching/assignment path. It inserts
  orders into routes, groups bundles by lateness/readiness, and also uses a
  Hungarian cost matrix. It is not evidence that Tomato Live should adopt a
  fixed buffering delay.
- `routeplan.cpp` rejects unreachable routes, checks capacity and delivery
  deadlines, and computes delivered times from the route sequence.

## Mathematical specification (independent notation)

Let `R` be available riders, `O` ready orders, and `P(r,o)` the set of legal
pickup/dropoff sequences for rider `r` and order or order-pack `o`. Let
`feasible(p)` enforce capacity, reachability, pickup readiness and deadline
constraints. Define:

`c(r,o) = min { route_cost(p) : p in P(r,o), feasible(p) }`.

An unavailable pair has `c(r,o) = +infinity`. The assignment stage chooses a
partial one-to-one matching minimizing the finite cost matrix, with unmatched
rows/columns represented by a sufficiently large sentinel. For a batch, a
route cost may include delivery delay, service delay and route distance, but
the weights must be calibrated and evaluated against waiting/tail-delay
metrics rather than assumed beneficial.

For sparse graph construction, let `L(o)` be a lower bound on the cost of
reaching order `o` from the current expansion node. A safe best-first pruning
rule may stop only when the next queue lower bound is no better than the
current admissible cutoff, or when an independently established feasibility
radius has been exhausted. A fixed top-K nearest list is not such a bound.

For angular movement awareness, let `theta(v)` be the bearing from the
current node toward the order’s destination and `theta(q)` the bearing toward
candidate node `q`. One independent heuristic is:

`h(q) = (1 - cos(theta(q) - theta(v))) / 2`.

The combined priority can be `alpha * normalized_distance + (1-alpha) * h`.
It is a search ordering heuristic unless the distance and angular terms have
valid lower-bound semantics; it must not be used to claim exact nearest or
complete feasible-candidate enumeration by itself.

## Original pseudocode

```text
candidate_pairs(riders, orders, graph, limits):
    pairs = empty map
    for order in orders:
        queue = priority queue seeded with order.pickup
        visited = empty set
        while queue not empty:
            node, lower_bound = queue.pop_min()
            if node in visited: continue
            if safe_cutoff_exists(lower_bound, limits): break
            visited.add(node)
            for order2 at node:
                if order2 is order: continue
                plan = best_legal_interleaving(order, order2)
                if plan is feasible: pairs.add(order, order2, plan)
            for neighbor in graph[node]:
                score = distance_lower_bound(neighbor)
                       + angular_weight * angular_heuristic(neighbor)
                queue.push(neighbor, score)
    return pairs

batch_and_assign(riders, ready_orders):
    graph = candidate_pairs(riders, ready_orders, road_graph, limits)
    clusters = singleton_clusters(ready_orders)
    while a legal merge improves the chosen cluster objective:
        choose the lowest-cost edge under the batch-size and merge limits
        merge the two clusters
        recompute only edges touching the merged cluster
    for rider, cluster in product(riders, clusters):
        plan[rider, cluster] = best_feasible_route(rider, cluster)
        cost[rider, cluster] = route_cost(plan[rider, cluster])
    matching = minimum_cost_partial_assignment(cost)
    return matching
```

The pseudocode is a research abstraction, not production dispatch code. Any
Tomato Live integration would need a feature flag, durable dispatch jobs,
PostgreSQL-authoritative claim/slot constraints, evaluator-compatible route
ordering, and explicit rollback behavior.
