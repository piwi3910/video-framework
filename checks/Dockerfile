FROM python:3.13-slim
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg libegl1 libgles2 && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
# On its own layer, so a code change doesn't download 1 GB again.
COPY models.py .
RUN python models.py /models
COPY words.py measure.py lips.py service.py ./
RUN useradd --system --no-create-home checks
USER checks
ENV CHECKS_MODELS=/models PYTHONUNBUFFERED=1
EXPOSE 8090
HEALTHCHECK --start-period=60s CMD ["python", "-c", "import urllib.request as u; u.urlopen('http://127.0.0.1:8090/health', timeout=5)"]
# There is no login. Publish the port only on a private address.
CMD ["python", "service.py", "--host", "0.0.0.0"]
