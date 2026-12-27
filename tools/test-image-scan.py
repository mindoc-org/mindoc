import runpy
import unittest
from pathlib import Path

checks = runpy.run_path(str(Path(__file__).with_name("check-image-scan.py")))
check = checks["check"]
check_calibre = checks["check_calibre"]


class ScanTest(unittest.TestCase):
    def test_calibre_affected_component(self):
        package = {"name": "calibre", "version": "9.21.0"}
        report = {"matches": [{"artifact": package, "vulnerability": {"severity": "Critical", "id": cve}}
                              for cve in ("CVE-2011-4124", "CVE-2011-4125", "CVE-2011-4126")]}
        check_calibre(report, "9.21.0", False)
        with self.assertRaisesRegex(ValueError, "Calibre findings"):
            check_calibre(report, "9.21.0", True)
        with self.assertRaisesRegex(ValueError, "Calibre findings"):
            check_calibre(report, "9.22.0", False)
        report["matches"][0]["vulnerability"]["id"] = "another-critical-finding"
        with self.assertRaisesRegex(ValueError, "another-critical-finding"):
            check_calibre(report, "9.21.0", False)

    def test_coverage_and_gate(self):
        os = {"Type": "ubuntu", "Target": "ubuntu", "Packages": [{"Name": "libc6"}]}
        go = {"Type": "gobinary", "Target": "mindoc/mindoc_linux_arm64", "Packages": [{"Name": "stdlib"}]}
        for results in ([], [os], [go], [os, dict(go, Packages=[])]):
            with self.assertRaises(ValueError):
                check({"Results": results}, "arm64")
        report = {"Results": [os, go]}
        check(report, "arm64")
        with self.assertRaises(ValueError):
            check(report, "amd64")
        go["Vulnerabilities"] = [{"VulnerabilityID": "test", "Severity": "HIGH",
                                  "PkgName": "stdlib", "FixedVersion": "fixed"}]
        with self.assertRaisesRegex(ValueError, "fixable"):
            check(report, "arm64")


if __name__ == "__main__":
    unittest.main()
