"""Optional PyRCA inference in a bounded child. No trial context crosses stdin."""
from functools import lru_cache
from importlib import metadata
import json
import math
from pathlib import Path
import subprocess
import sys

from e1 import AUX, CONFIG, NOISE, ROOTS


def installed():
    try:
        return metadata.version("sfr-pyrca")
    except metadata.PackageNotFoundError:
        return None


def runtime():
    versions = {"python":sys.version.split()[0], "sfr-pyrca":installed()}
    for name in ("numpy","pandas","networkx","scipy","scikit-learn","pyparsing","dill","PyYAML","tqdm"):
        try:
            versions[name]=metadata.version(name)
        except metadata.PackageNotFoundError:
            versions[name]=None
    return versions


def predict(observed):
    if installed() != CONFIG["pyrca"]:
        raise RuntimeError("PyRCA unavailable")
    return _run(tuple(sorted(observed.items())))


@lru_cache(maxsize=32)
def _run(items):
    try:
        proc = subprocess.run([sys.executable, str(Path(__file__).resolve())],
                              input=json.dumps(dict(items)), text=True, capture_output=True,
                              timeout=CONFIG["timeout_s"], check=True)
        result = json.loads(proc.stdout)
        if (not isinstance(result,list) or len(result)!=len(ROOTS) or
                any(type(x) not in (int,float) or not 0<=x<=1 for x in result)
                or not math.isclose(sum(result),1.,abs_tol=1e-8)):
            raise ValueError("invalid posterior")
        return tuple(result)
    except subprocess.TimeoutExpired as error:
        raise TimeoutError from error
    except (ValueError,OSError,subprocess.CalledProcessError) as error:
        raise RuntimeError from error


def network(observed):
    import pandas as pd
    from pyrca.analyzers.bayesian import BayesianNetwork, BayesianNetworkConfig
    from pyrca.thirdparty.pgmpy.factors.discrete import TabularCPD
    from pyrca.thirdparty.pgmpy.inference import VariableElimination

    # A single categorical root, NOT four independent binary marginals.
    # The main-point symptom was conditioned on by the shared detector.
    nodes = ["cause", *("true_"+p for p in AUX), *AUX]
    graph = pd.DataFrame(0,index=nodes,columns=nodes)
    tables = [TabularCPD("cause",4,[[v] for v in CONFIG["prior"]])]
    for i,p in enumerate(AUX):
        latent = "true_"+p
        graph.loc["cause",latent] = graph.loc[latent,p] = 1
        loss = [int(i>=j) for j in range(4)]
        error = NOISE[p][0]
        tables.extend([
            TabularCPD(latent,2,[[1-x for x in loss],loss],evidence=["cause"],evidence_card=[4]),
            TabularCPD(p,2,[[1-error,error],[error,1-error]],evidence=[latent],evidence_card=[2])])
    model = BayesianNetwork(BayesianNetworkConfig(graph=graph)).bayesian_model
    model.add_cpds(*tables)
    model.check_model()
    return VariableElimination(model).query(["cause"],evidence=observed,show_progress=False).values.tolist()


if __name__ == "__main__":
    print(json.dumps(network(json.load(sys.stdin)),allow_nan=False))
