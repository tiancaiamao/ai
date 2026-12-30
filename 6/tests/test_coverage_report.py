#!/usr/bin/env python3
import importlib.util
import tempfile
import unittest
from pathlib import Path

spec = importlib.util.spec_from_file_location("coverage_report", Path(__file__).parents[1] / "scripts" / "coverage_report.py")
report = importlib.util.module_from_spec(spec)
spec.loader.exec_module(report)


class CoverageReportTest(unittest.TestCase):
    def test_merge_image_local_ids_and_report_unseen_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "modules").mkdir()
            (root / "modules/a.ta").write_text("fn a() {}\n")
            (root / "modules/unseen.ta").write_text("fn b() {}\n")
            for tag, count in [("one", 0), ("two", 3)]:
                maps = root / "raw/maps" / tag
                dumps = root / "raw/dumps" / tag
                maps.mkdir(parents=True)
                dumps.mkdir(parents=True)
                (maps / "map.covmap").write_text(f"0 {root}/modules/a.ta:0 a\n1 {root}/modules/a.ta:1 a\n2 {root}/vendor/lib.ta:1 ignored\n")
                (dumps / "run.cov").write_text(f"0 {count}\n1 {count}\n")
            result = report.collect(root, root / "raw")
            self.assertEqual(result["rows"][("modules/a.ta", 1, "a")], 3)
            self.assertEqual(result["unseen"], ["modules/unseen.ta"])
            self.assertNotIn(("vendor/lib.ta", 1, "ignored"), result["rows"])
            self.assertEqual(report.collect(root, root / "raw", {"one"})["rows"][("modules/a.ta", 1, "a")], 0)

    def test_main_entry_and_import_names_merge(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / 'src').mkdir()
            (root / 'src/main.ta').write_text('fn helper() {}\n')
            for tag, name, count in [('import', 'main~12345$helper', 2), ('entry', 'helper', 3), ('public', 'main~12345.helper', 4)]:
                maps = root / 'raw/maps' / tag
                dumps = root / 'raw/dumps' / tag
                maps.mkdir(parents=True)
                dumps.mkdir(parents=True)
                (maps / 'map.covmap').write_text(f'0 {root}/src/main.ta:0 {name}\n')
                (dumps / 'run.cov').write_text(f'0 {count}\n')
            rows = report.collect(root, root / 'raw')['rows']
            self.assertEqual(rows, {('src/main.ta', 0, 'helper'): 9})

    def test_missing_dump_is_error(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            maps = root / "raw/maps/one"
            maps.mkdir(parents=True)
            (maps / "map.covmap").write_text(f"0 {root}/modules/a.ta:1 a\n")
            with self.assertRaises(ValueError):
                report.collect(root, root / "raw")


if __name__ == "__main__":
    unittest.main()
