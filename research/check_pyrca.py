"""Direct PyRCA integration gate. No fallback, no trial data or truth labels."""
import hashlib
import itertools
import json
import math
import sys
from pathlib import Path

import e1
import pyrca_adapter as adapter


def verify():
    results = []
    for row in itertools.product((True, False, None), repeat=3):
        speech = {p: v for p, v in zip(e1.AUX, row) if v is not None}
        if not speech:
            continue
        evidence = {p: int(not v) for p, v in speech.items()}
        expected = e1.posterior(speech)
        actual = adapter.predict(evidence)
        delta = max(abs(x-y) for x, y in zip(actual, expected, strict=True))
        if not math.isfinite(delta) or delta > 1e-8:
            raise ValueError(f"posterior mismatch for {speech}: {actual} vs {expected}")
        model = e1.infer("e1_pyrca", speech, adapter.predict)
        baseline = e1.infer("e1_bayes", speech)
        if model.get("fallback") or any(model[k] != baseline[k] for k in ("causes", "abstention")):
            raise ValueError(f"decision mismatch for {speech}: {model} vs {baseline}")
        results.append(dict(speech=speech, evidence=evidence, expected=expected, actual=actual,
                            max_abs_error=delta, causes=model["causes"], abstention=model["abstention"]))
    def forbidden(_):
        raise AssertionError("model invoked on empty evidence")
    empty = e1.infer("e1_pyrca", {}, forbidden)
    if len(results) != 26 or empty["abstention"] != "no_auxiliary_evidence" or empty["scores"]:
        raise ValueError("incomplete matrix or invalid empty evidence response")
    import pyrca
    base = Path(pyrca.__file__).parent
    names = ("base.py", "analyzers/bayesian.py", "thirdparty/pgmpy/factors/discrete/CPD.py",
             "thirdparty/pgmpy/factors/discrete/DiscreteFactor.py", "thirdparty/pgmpy/inference/ExactInference.py")
    return dict(runtime=adapter.runtime(), config=e1.CONFIG, roots=e1.ROOTS,
                module_sha256={n: hashlib.sha256((base/n).read_bytes()).hexdigest() for n in names},
                patterns=len(results), max_abs_error=max(r["max_abs_error"] for r in results),
                empty=empty, results=results)


if __name__ == "__main__":
    json.dump(verify(), sys.stdout, allow_nan=False, indent=2)
    print()
