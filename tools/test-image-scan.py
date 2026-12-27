import runpy
import unittest
from pathlib import Path

check = runpy.run_path(str(Path(__file__).with_name("check-image-scan.py")))["check"]


class ScanTest(unittest.TestCase):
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
