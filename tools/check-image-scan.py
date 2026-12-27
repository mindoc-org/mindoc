"""Require coverage of both OS and MinDoc before accepting a Trivy report."""
import json
import sys
from pathlib import Path


def check(report, arch):
    results = report["Results"]
    for kind, target in [("ubuntu", None), ("gobinary", "mindoc/mindoc_linux_" + arch)]:
        if not any(r["Type"] == kind and r.get("Packages") and
                   (not target or r["Target"].lstrip("/") == target) for r in results):
            raise ValueError(f"missing {kind} package inventory for {arch}")
    blocking = []
    for result in results:
        print(result["Target"], len(result.get("Packages", [])), "packages")
        for vuln in result.get("Vulnerabilities", []):
            print(vuln["VulnerabilityID"], vuln["Severity"], vuln["PkgName"],
                  vuln.get("FixedVersion", "no fix"))
            if vuln.get("FixedVersion"):
                blocking.append(vuln["VulnerabilityID"])
    if blocking:
        raise ValueError(f"fixable HIGH/CRITICAL findings: {blocking}")


if __name__ == "__main__":
    check(json.loads(Path(sys.argv[1]).read_text()), sys.argv[2])
