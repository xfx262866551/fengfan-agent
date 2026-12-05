FROM python:3.12-slim

WORKDIR /app
ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    EVAL_RAGAS_HOST=0.0.0.0 \
    EVAL_RAGAS_PORT=8022

COPY requirements.txt /app/requirements.txt
RUN pip install --no-cache-dir -r /app/requirements.txt

COPY app.py /app/app.py

RUN useradd --create-home --shell /usr/sbin/nologin evaluser \
    && chown -R evaluser:evaluser /app
USER evaluser

EXPOSE 8022
HEALTHCHECK --interval=30s --timeout=5s --retries=3 --start-period=10s \
  CMD python -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8022/healthz', timeout=3)"

CMD ["python", "app.py"]
