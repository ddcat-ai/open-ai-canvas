ARG PYTHON_RUNTIME_IMAGE=python:3.12-slim-bookworm
FROM ${PYTHON_RUNTIME_IMAGE}
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 OMP_NUM_THREADS=1 REFERENCE_LAYOUT_BIND=0.0.0.0
RUN apt-get update && apt-get install -y --no-install-recommends fonts-noto-cjk libgl1 libglib2.0-0 \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY requirements.lock ./requirements.txt
RUN pip install --no-cache-dir -r requirements.txt
COPY layout.py server.py model-manifest.json ./
RUN python -c "import hashlib,json,pathlib,rapidocr_onnxruntime; root=pathlib.Path(rapidocr_onnxruntime.__file__).parent/'models'; manifest=json.load(open('model-manifest.json')); assert all(hashlib.sha256((root/f['file']).read_bytes()).hexdigest()==f['sha256'] for f in manifest['files'])"
USER 65532:65532
EXPOSE 8087
HEALTHCHECK --interval=20s --timeout=3s --start-period=30s CMD python -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8087/health',timeout=2).read()"
CMD ["python", "server.py"]
