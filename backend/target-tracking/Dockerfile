FROM python:3.11-slim
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg && rm -rf /var/lib/apt/lists/*
WORKDIR /worker
COPY requirements.txt .
RUN pip install --no-cache-dir torch==2.5.1 torchvision==0.20.1 --index-url https://download.pytorch.org/whl/cpu && SAM2_BUILD_CUDA=0 pip install --no-cache-dir --no-build-isolation -r requirements.txt
COPY worker.py .
ENV TARGET_DEVICE=cpu TARGET_THREADS=2 HF_HOME=/models
EXPOSE 8096
CMD ["uvicorn", "worker:app", "--host", "0.0.0.0", "--port", "8096", "--workers", "1"]
