import importlib.util
import pathlib
import sys
import tempfile
import unittest

sys.path.insert(0, str(pathlib.Path(__file__).parent))
spec = importlib.util.spec_from_file_location('run_cases', pathlib.Path(__file__).with_name('run_cases.py'))
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)


class RunnerTest(unittest.TestCase):
    def test_session_root_uses_git_root(self):
        root = runner.sanitized_session_root()
        git_root = runner.subprocess.check_output(['git', '-C', str(runner.REPO), 'rev-parse', '--show-toplevel'], text=True).strip()
        self.assertEqual(root.name, '--' + git_root.lstrip('/').replace('/', '-') + '--')

    def test_turn_end_requires_end_turn(self):
        self.assertTrue(runner.completed_turns(['end_turn', 'end_turn'], 2))
        self.assertFalse(runner.completed_turns(['cancelled'], 1))
        self.assertFalse(runner.completed_turns([], 1))

    def test_binary_can_be_selected_for_instrumented_e2e(self):
        self.assertEqual(runner.e2e_binary({'E2E_AI_BIN': '/tmp/instrumented-ai'}), '/tmp/instrumented-ai')
        self.assertEqual(runner.e2e_binary({}), str(runner.REPO / 'bin' / 'ai'))

    def test_killed_is_the_expected_terminal_run_status(self):
        self.assertTrue(runner.run_stopped({'status': 'killed'}))
        self.assertFalse(runner.run_stopped({'status': 'running'}))
        self.assertFalse(runner.run_stopped({}))

    def test_session_for_run_uses_recorded_identity(self):
        with tempfile.TemporaryDirectory() as tmp:
            old = runner.AI6
            try:
                runner.AI6 = pathlib.Path(tmp)
                run = runner.AI6 / 'runs/my-run'
                run.mkdir(parents=True)
                (run / 'run.json').write_text('{"session": "session-owned"}')
                self.assertEqual(runner.run_session_dir('my-run'), runner.sanitized_session_root() / 'session-owned')
            finally:
                runner.AI6 = old

    def test_snapshot_tracks_nested_sessions(self):
        with tempfile.TemporaryDirectory() as tmp:
            old = runner.AI6
            try:
                runner.AI6 = pathlib.Path(tmp)
                (runner.AI6 / 'sessions/--repo--/session-a').mkdir(parents=True)
                self.assertEqual(runner.sess_dirs_snapshot(), {pathlib.Path('--repo--/session-a')})
            finally:
                runner.AI6 = old


if __name__ == '__main__':
    unittest.main()
