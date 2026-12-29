FROM python:3.13-slim
# Blender's own libraries, and OpenGL in software for the clips.
RUN apt-get update && apt-get install -y --no-install-recommends libegl1 libgl1 libgl1-mesa-dri libsm6 libxfixes3 libxi6 libxkbcommon0 libxrender1 libxt6 && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
COPY schema.json setcode.py render.py service.py ./
RUN useradd --system --create-home sets
USER sets
ENV PYTHONUNBUFFERED=1
EXPOSE 8091
HEALTHCHECK --start-period=60s CMD ["python", "-c", "import urllib.request as u; u.urlopen('http://127.0.0.1:8091/health', timeout=5)"]
# There is no login. Publish the port only on a private address.
CMD ["python", "service.py", "--host", "0.0.0.0"]
