import json
import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).parent.parent
sys.path.insert(0, str(ROOT))


@pytest.fixture
def kitchen():
    return json.loads((ROOT / "examples" / "kitchen.json").read_text())
