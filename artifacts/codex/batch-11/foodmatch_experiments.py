"""Independent deterministic FoodMatch-inspired research experiments.

This is isolated from production dispatch and uses no FoodMatch source code.
"""
from __future__ import annotations
import json, math, random, statistics, time
from dataclasses import dataclass
from scipy.optimize import linear_sum_assignment

@dataclass(frozen=True)
class Rider:
    ident: int; x: float; y: float; heading: float; capacity: int

@dataclass(frozen=True)
class Order:
    ident: int; px: float; py: float; dx: float; dy: float; age: float

def distance(ax, ay, bx, by): return math.hypot(ax-bx, ay-by)
def bearing(ax, ay, bx, by): return math.atan2(by-ay, bx-ax)
def angle_delta(a, b): return abs((a-b+math.pi) % (2*math.pi)-math.pi)

def route_eval(rider, order):
    pickup = distance(rider.x, rider.y, order.px, order.py)
    direct = distance(order.px, order.py, order.dx, order.dy)
    direction = bearing(order.px, order.py, order.dx, order.dy)
    heading_ok = angle_delta(rider.heading, bearing(rider.x, rider.y, order.px, order.py)) <= math.radians(105)
    feasible = rider.capacity >= 1 and heading_ok and pickup + direct <= 95
    return feasible, pickup + direct + 3.0 * angle_delta(rider.heading, direction) / math.pi

def pruning_snapshot(seed, adversarial):
    rng = random.Random(seed)
    orders = []
    for i in range(24):
        px, py = rng.uniform(-30, 30), rng.uniform(-30, 30)
        dx, dy = px+rng.uniform(-25, 25), py+rng.uniform(-25, 25)
        orders.append(Order(i, px, py, dx, dy, rng.uniform(0, 180)))
    riders = [Rider(i, rng.uniform(-80,80), rng.uniform(-80,80), rng.uniform(-math.pi,math.pi), 1) for i in range(64)]
    if adversarial:
        o = orders[0]
        for i in range(10): riders[i] = Rider(i, o.px+(i+1)*.4, o.py, math.pi, 0 if i < 5 else 1)
        riders[10] = Rider(10, o.px+30, o.py, 0.0, 1)
    return riders, orders

def pruning_case(seed, adversarial):
    riders, orders = pruning_snapshot(seed, adversarial)
    feasible_pairs = set(); sparse_pairs = set()
    stats = {n: {'candidate_evaluations': 0, 'route_evaluations': 0, 'feasible_pairs': 0, 'cost': 0.0} for n in ('baseline_geo','sparse_best_first_k8','route_aware_filter')}
    started = time.perf_counter()
    for order in orders:
        within = sorted((distance(r.x,r.y,order.px,order.py), r) for r in riders if distance(r.x,r.y,order.px,order.py) <= 100)
        for _, rider in within:
            ok, cost = route_eval(rider, order); stats['baseline_geo']['candidate_evaluations'] += 1; stats['baseline_geo']['route_evaluations'] += 1
            if ok: feasible_pairs.add((order.ident,rider.ident)); stats['baseline_geo']['feasible_pairs'] += 1; stats['baseline_geo']['cost'] += cost
        for _, rider in within[:8]:
            stats['sparse_best_first_k8']['candidate_evaluations'] += 1; ok, cost = route_eval(rider, order); stats['sparse_best_first_k8']['route_evaluations'] += 1
            if ok: sparse_pairs.add((order.ident,rider.ident)); stats['sparse_best_first_k8']['feasible_pairs'] += 1; stats['sparse_best_first_k8']['cost'] += cost
        compatible = [r for _,r in within if r.capacity >= 1 and angle_delta(r.heading,bearing(r.x,r.y,order.px,order.py)) <= math.radians(105)]
        stats['route_aware_filter']['candidate_evaluations'] += len(compatible)
        for rider in compatible:
            stats['route_aware_filter']['route_evaluations'] += 1; ok, cost = route_eval(rider, order)
            if ok: stats['route_aware_filter']['feasible_pairs'] += 1; stats['route_aware_filter']['cost'] += cost
    for value in stats.values(): value['mean_feasible_route_cost'] = round(value.pop('cost')/max(1, value['feasible_pairs']),4)
    return {'seed':seed,'adversarial':adversarial,'orders':len(orders),'riders':len(riders),'ground_truth_feasible_pairs':len(feasible_pairs),**stats,'sparse_missed_feasible_pairs':len(feasible_pairs-sparse_pairs),'elapsed_ms':round((time.perf_counter()-started)*1000,3)}

def greedy_fifo(costs, ages):
    unused = set(range(len(costs))); pairs=[]
    for oi in sorted(range(len(costs)), key=lambda i:(-ages[i],i)):
        if not unused: break
        ri=min(unused,key=lambda r:(costs[oi][r],r)); unused.remove(ri); pairs.append((oi,ri))
    return pairs

def matching_metrics(pairs, orders, costs, now):
    waits=[max(0,now-orders[o].age) for o,_ in pairs]; routes=[costs[o][r] for o,r in pairs]
    return {'matched':len(pairs),'mean_route':round(statistics.mean(routes),4),'pickup_route_proxy':round(statistics.mean(routes),4),'mean_wait':round(statistics.mean(waits),4),'tail_wait':round(max(waits,default=0),4),'starved':len(orders)-len(pairs),'deadline_violations':sum(v>240 for v in waits)}

def matching_case(seed, dispatch_delay=0.0):
    rng=random.Random(seed); now=600+dispatch_delay
    riders=[Rider(i,rng.uniform(-50,50),rng.uniform(-50,50),0,1) for i in range(16)]
    orders=[Order(i,rng.uniform(-40,40),rng.uniform(-40,40),rng.uniform(-40,40),rng.uniform(-40,40),rng.uniform(0,600)) for i in range(16)]
    costs=[[distance(r.x,r.y,o.px,o.py)+distance(o.px,o.py,o.dx,o.dy) for r in riders] for o in orders]
    age=[[costs[o][r]-.20*max(0,now-orders[o].age) for r in range(len(riders))] for o in range(len(orders))]
    batch=[[age[o][r]-(4 if abs(orders[o].px-riders[r].x)<12 else 0) for r in range(len(riders))] for o in range(len(orders))]
    strategies={}
    for name,matrix,pairs in [('fifo_nearest',costs,greedy_fifo(costs,[o.age for o in orders])),('minimum_cost',costs,list(zip(*linear_sum_assignment(costs)))),('age_aware',age,list(zip(*linear_sum_assignment(age)))),('batch_aware',batch,list(zip(*linear_sum_assignment(batch))))]: strategies[name]=matching_metrics(pairs,orders,costs,now)
    return {'seed':seed,'dispatch_delay_seconds':dispatch_delay,'orders':len(orders),'riders':len(riders),'strategies':strategies}

def main():
    print(json.dumps({'experiment':'independent_foodmatch_inspired','pruning':[pruning_case(20261224,False),pruning_case(20261225,True)],'matching':[matching_case(s) for s in range(20261224,20261229)],'fixed_420s_delay':[matching_case(s,420) for s in range(20261224,20261229)]},sort_keys=True,indent=2))

if __name__ == '__main__': main()
