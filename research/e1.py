"""Closed-set E1 experiment. Inputs are only aligned target-speech observations.
No IO, access to labels, archives, instrument status or unrequested measurements.
"""
from math import log2, isclose
from itertools import combinations

AUX = ("A1", "A2", "A3")
ROOTS = ("A01", "A02", "A03", "A04")
PAIRS = {"e1_pair_" + a[-1]+b[-1]: (a,b) for a,b in combinations(AUX,2)}
SIX = ("e1_strict", "e1_bayes", "e1_pyrca")
TWO = (*PAIRS, "e1_branch", "e1_gain", "e1_plan")
METHODS = SIX + TWO
VERSION = "e1-1.0"
VARIANTS = ("clean","lost_A1","lost_A2","lost_A3","flip_A2","conflict","group_loss")
# Illustrative conditional flip rate and missing probability. Not field estimates.
NOISE = {"A1": (.02,.02), "A2": (.10,.10), "A3": (.02,.02)}
CONFIG = dict(version=VERSION, noise=NOISE, threshold=.8, mass=.9, calibrated=False,
              prior=[.25]*4, roots=ROOTS, pyrca="1.0.1", timeout_s=8)


def likelihood(point, value, index):
    error, loss = NOISE[point]
    if value is None:
        return loss
    expected = AUX.index(point) < index
    return (1-loss) * (1-error if expected == value else error)


def update(prior, point, value):
    weights = [p*likelihood(point,value,i) for i,p in enumerate(prior)]
    total = sum(weights)
    return total, [v/total for v in weights]


def posterior(values):
    weights = CONFIG["prior"]
    for point in AUX:
        if values.get(point) is not None:
            _, weights = update(weights,point,values[point])
    return weights


def choose(method, available, values, remaining):
    """Minimize expected residual entropy (unit costs) or terminal 0-1 loss."""
    if method in SIX:
        return available[0]
    if method in PAIRS:
        return next((p for p in PAIRS[method] if p in available), None)
    if method == "e1_branch":
        first = "A2" if "A2" not in values else ("A3" if values["A2"] else "A1")
        return first if first in available else available[0]

    def risk(prior, options, point, depth):
        score = 0.
        rest = [p for p in options if p != point]
        for value in (False,True,None):
            prob, after = update(prior,point,value)
            if method == "e1_gain":
                loss = -sum(x*log2(x) for x in after if x)
            elif depth > 1 and rest:
                loss = min(risk(after,rest,p,depth-1) for p in rest)
            else:
                loss = 1-max(after)
            score += prob*loss
        return score

    weights = posterior(values)
    return min(available,key=lambda p:(round(risk(weights,available,p,remaining),12),p))


def compatible(values):
    return [r for i,r in enumerate(ROOTS)
            if all(v is None or v == (AUX.index(p)<i) for p,v in values.items())]


def infer(method, values, model=None):
    supported = compatible(values)
    base = dict(causes=[], scores={}, abstention=None, compatible=supported)
    if not any(v is not None for v in values.values()):
        return dict(base, causes=list(ROOTS), abstention="no_auxiliary_evidence")
    if method == "e1_strict":
        return dict(base, causes=supported or list(ROOTS),
                    abstention="conflict" if not supported else "ambiguous" if len(supported)>1 else None)
    if method == "e1_pyrca":
        try:
            if model is None:
                raise RuntimeError("no model")
            weights = model({p:int(not v) for p,v in values.items() if v is not None})
        except (TimeoutError, RuntimeError) as exc:
            reason = "model_timeout" if isinstance(exc,TimeoutError) else "model_unavailable"
            return dict(infer("e1_strict",values),fallback=reason,actual_method="e1_strict")
    else:
        weights = posterior(values)
    ranked = sorted(zip(ROOTS,weights),key=lambda x:(-x[1],x[0]))
    base["scores"] = dict(ranked)
    if not supported:
        return dict(base, causes=list(ROOTS), abstention="conflict")
    if ranked[0][1] > CONFIG["threshold"] and ranked[0][0] in supported:
        return dict(base,causes=[ranked[0][0]])
    total = 0.
    for i,(key,score) in enumerate(ranked):
        if i>=2 and total>=CONFIG["mass"] and not isclose(score,ranked[i-1][1]):
            break
        base["causes"].append(key)
        total += score
    return dict(base,abstention="below_threshold")
