import os
import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).parent.parent))


@pytest.fixture(scope="session")
def checker():
    """The real models. Set CHECKS_MODELS to a folder that models.py has filled."""
    folder = os.environ.get("CHECKS_MODELS")
    if not folder:
        pytest.skip("CHECKS_MODELS is not set")
    import models
    from measure import Checker

    return Checker(models.fetch(Path(folder)))


@pytest.fixture(scope="session")
def media():
    folder = os.environ.get("CHECKS_MEDIA")
    if not folder:
        pytest.skip("CHECKS_MEDIA is not set")
    return Path(folder)
