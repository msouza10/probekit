FROM python:3.12-slim

LABEL org.opencontainers.image.source="https://github.com/msouza10/probekit"

ENV PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1

WORKDIR /voucher-collector
COPY pyproject.toml ./

RUN python -c "import tomllib; print('\n'.join(tomllib.load(open('pyproject.toml', 'rb'))['project']['dependencies']))" > requirements.txt \
    && pip install --no-cache-dir --no-compile --only-binary=:all: -r requirements.txt \
    && rm requirements.txt

COPY . ./

USER nobody

CMD ["python", "-m", "voucher_collector.job"]
