import os  # noqa: F401
x = os.sep  # type: ignore[attr-defined]
y = 1  # pylint: disable=invalid-name
if x:  # pragma: no cover
    pass
s = "# noqa inside a string does not fire"
# a comment about type: hints does not fire
