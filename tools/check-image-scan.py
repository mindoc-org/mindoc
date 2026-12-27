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


def check_calibre(report, version, helper_present):
    # Ubuntu's CVE-2011-4124/4125/4126 records all name devices/linux_mount_helper.c.
    # CPE matches do not establish that this optional setuid helper is installed.
    blocking = []
    for match in report["matches"]:
        vuln, package = match["vulnerability"], match["artifact"]
        cve = vuln["id"]
        print(cve, vuln["severity"], package["name"], package["version"])
        if (cve in {"CVE-2011-4124", "CVE-2011-4125", "CVE-2011-4126"}
                and package["name"] == "calibre" and package["version"] == version == "9.21.0"
                and not helper_present):
            print(cve, "not affected: no mount helper or setuid executable in /opt/calibre")
        elif vuln["severity"].lower() in {"high", "critical"}:
            blocking.append(cve)
    if blocking:
        raise ValueError(f"Calibre findings: {blocking}")


if __name__ == "__main__":
    report = json.loads(Path(sys.argv[1]).read_text())
    if len(sys.argv) == 3:
        check(report, sys.argv[2])
    else:
        check_calibre(report, sys.argv[2], bool(sys.argv[3]))
