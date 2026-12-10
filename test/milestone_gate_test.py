import copy
import json
from pathlib import Path
import sys
import unittest
root=Path(__file__).resolve().parents[1]
sys.path.insert(0,str(root/'scripts'))
from milestone_gate import gate

class GateTests(unittest.TestCase):
    def setUp(self): self.data=json.loads((root/'docs/MILESTONE-GATES.json').read_text())
    def test_current_release_blocked(self):
        self.assertGreater(len(gate(self.data,'0.7.0')),0)
        self.assertEqual(gate(self.data,'0.7.0')[0][0],'0.1.0')
    def test_missing_milestone_fails_closed(self):
        self.data['milestones'].pop(0)
        with self.assertRaises(ValueError): gate(self.data,'0.7.0')
    def test_pass_without_evidence_rejected(self):
        self.data['milestones'][0]['criteria'][0]['evidence']=' '
        with self.assertRaises(ValueError): gate(self.data,'0.7.0')
    def test_all_prior_pass_allows_next(self):
        for m in self.data['milestones'][:6]:
            for c in m['criteria']: c['status']='pass'; c['evidence']='test fixture'
        self.assertEqual(gate(self.data,'0.7.0'),[])
        self.assertTrue(gate(self.data,'0.7.0',release=True))
        self.assertTrue(gate(self.data,'1.0.0'))
