import pytest
import unittest


@pytest.mark.skip(reason="fires")
def test_a():
    pytest.skip("fires")


@pytest.mark.xfail
def test_b():
    text = "pytest.mark.skip inside a string does not fire"
    assert text


class T(unittest.TestCase):
    @unittest.skip("fires")
    def test_c(self):
        self.skipTest("fires")
