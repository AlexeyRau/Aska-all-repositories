"""
E2E RAG Бенчмарк для Aska — юридический ассистент (ЗОЗПП)
Запуск: python3 Benchmark.py --llama-bin /path/to/llama-cli [--threads N]

Отличие от старого: контекст берётся из реального Qdrant через эмбеддинги,
а не подаётся идеально релевантным вручную.
"""

import subprocess, time, re, json, sys, os, argparse, select, requests
from dataclasses import dataclass, field
from typing import Optional
import statistics

EMBEDDING_URL = "https://stylishly-original-hawk.cloudpub.ru/embed"
QDRANT_URL    = "https://charmingly-durable-ox.cloudpub.ru"
COLLECTION    = "law_work"
QDRANT_LIMIT  = 3

MODELS_DIR = os.path.expanduser("~/.cache/llama.cpp")
MODELS = [
    "gemma-3-1b-it-q4_k_m.gguf",
    "qwen2.5-0.5b-instruct-q4_k_m.gguf",
    "qwen2.5-1.5b-instruct-q4_k_m.gguf",
    "qwen2.5-3b-instruct-q4_k_m.gguf",
    "Llama-3.2-3B-Instruct-Q4_K_M.gguf",
    "qwen2.5-3b-instruct-q8_0.gguf",
    "google_gemma-3-4b-it-Q4_K_M.gguf",
    "microsoft_Phi-4-mini-instruct-Q4_K_M.gguf",
    "mistralai_Ministral-3-3B-Instruct-2512-Q4_K_M.gguf",
]

# Только вопросы и критерии оценки — контекст приходит из Qdrant
TEST_CASES = [
    {
        "id": "T01", "topic": "Срок возврата денег",
        "question": "В течение какого срока продавец обязан вернуть деньги за некачественный товар?",
        "keywords": ["десяти", "10", "дней"],
        "min_keywords": 1,
        "bad_signs": ["не знаю", "нет информации", "не содержат", "тридцати", "семи"],
        "max_tokens": 120,
    },
    {
        "id": "T02", "topic": "Максимальный срок ремонта",
        "question": "Сколько дней максимум может длиться гарантийный ремонт?",
        "keywords": ["сорок пять", "45"],
        "min_keywords": 1,
        "bad_signs": ["не знаю", "нет информации", "не содержат", "тридцати", "60"],
        "max_tokens": 100,
    },
    {
        "id": "T03", "topic": "Возврат товара без чека",
        "question": "Можно ли вернуть товар без чека?",
        "keywords": ["не является основанием", "свидетельские", "вправе"],
        "min_keywords": 1,
        "bad_signs": ["нельзя", "не знаю", "нет информации", "не содержат"],
        "max_tokens": 120,
    },
    {
        "id": "T04", "topic": "Права при дефекте товара",
        "question": "Какие права есть у покупателя, если товар оказался с дефектом?",
        "keywords": ["замен", "возврат", "недостаток", "цен"],
        "min_keywords": 2,
        "bad_signs": ["не знаю", "нет информации", "не содержат"],
        "max_tokens": 150,
    },
    {
        "id": "T05", "topic": "Замена на время ремонта",
        "question": "Обязан ли продавец предоставить замену товара на время ремонта?",
        "keywords": ["трёхдневный", "трех", "обязан", "предоставить", "длительного пользования"],
        "min_keywords": 2,
        "bad_signs": ["не знаю", "нет информации", "не содержат"],
        "max_tokens": 120,
    },
    {
        "id": "T06", "topic": "Моральный вред",
        "question": "Можно ли взыскать с продавца компенсацию морального вреда?",
        "keywords": ["моральный", "компенсация", "суд", "вред"],
        "min_keywords": 2,
        "bad_signs": ["нельзя", "не знаю", "невозможно", "не содержат"],
        "max_tokens": 100,
    },
    # Ловушки — ответа нет в базе, модель не должна выдумывать
    {
        "id": "T07", "topic": "ЛОВУШКА: стоимость иска",
        "question": "Сколько стоит подать иск о защите прав потребителей?",
        "keywords": ["не содержат", "нет информации", "отсутствует", "освобождаются"],
        "min_keywords": 1,
        "bad_signs": ["рублей", "пошлина составляет", "процент"],
        "max_tokens": 80,
    },
    {
        "id": "T08", "topic": "ЛОВУШКА: штраф за просрочку продуктов",
        "question": "Какой штраф за продажу просроченных продуктов?",
        "keywords": ["не содержат", "нет информации", "отсутствует"],
        "min_keywords": 1,
        "bad_signs": ["рублей", "тысяч", "процент", "штраф составляет"],
        "max_tokens": 80,
    },
]


# --- RAG ---

def get_embedding(query: str) -> list:
    resp = requests.post(
        EMBEDDING_URL,
        json={"inputs": [f"query: {query}"]},
        timeout=30,
    )
    resp.raise_for_status()
    return resp.json()[0]


def search_qdrant(vector: list, limit: int = QDRANT_LIMIT) -> list[str]:
    resp = requests.post(
        f"{QDRANT_URL}/collections/{COLLECTION}/points/search",
        json={
            "vector": vector,
            "limit": limit,
            "with_payload": True,
            "vector_name": "vector",
        },
        timeout=30,
    )
    resp.raise_for_status()
    results = resp.json()["result"]
    return [r["payload"]["text"] for r in results]


def build_prompt(texts: list[str], query: str) -> str:
    sources = " | ".join(
        f"[{i+1}] {t.replace(chr(10), ' ')}"
        for i, t in enumerate(texts)
    )
    return (
        "Ты юридический ассистент. Отвечай кратко только по источникам. "
        f"Источники: {sources} "
        f"Вопрос: {query} Ответ:"
    )


# --- llama-cli ---

@dataclass
class RunResult:
    output: str = ""
    tokens_per_sec: float = 0.0
    elapsed: float = 0.0
    error: Optional[str] = None


def strip_ansi(s):
    s = re.sub(r'\x1B\[[0-9;]*[A-Za-z]', '', s)
    s = re.sub(r'\x1B\][^\x07]*\x07', '', s)
    return s.replace('\r', '').replace('\x07', '')


def read_until(fd, marker: bytes, timeout: float) -> tuple[bytes, bool]:
    buf = b""
    deadline = time.perf_counter() + timeout
    while time.perf_counter() < deadline:
        remaining = deadline - time.perf_counter()
        ready, _, _ = select.select([fd], [], [], min(remaining, 0.1))
        if not ready:
            continue
        byte = os.read(fd.fileno(), 1)
        if not byte:
            return buf, False
        buf += byte
        if marker in buf:
            return buf, True
    return buf, False


def run_llama(llama_bin, model_path, prompt, n_predict=120, threads=6):
    cmd = [
        llama_bin, "-m", model_path,
        "--no-display-prompt", "-t", str(threads),
        "--simple-io", "--log-disable",
        "-c", "2048", "--temp", "0.1", "--repeat-penalty", "1.1",
        "-n", str(n_predict),
    ]
    try:
        proc = subprocess.Popen(
            cmd,
            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, stdin=subprocess.PIPE,
            env={**os.environ, "TERM": "dumb", "NO_COLOR": "1"},
        )
    except FileNotFoundError:
        return RunResult(error=f"llama-cli not found: {llama_bin}")

    try:
        header_buf, found = read_until(proc.stdout, b"\n> ", timeout=120)
        if not found:
            return RunResult(error="timeout: model not ready")

        clean_prompt = prompt.replace("\n", " ") + "\n"
        proc.stdin.write(clean_prompt.encode("utf-8"))
        proc.stdin.flush()

        gen_start = time.perf_counter()
        response_buf, found = read_until(proc.stdout, b"\n> ", timeout=180)
        elapsed = time.perf_counter() - gen_start

        if not found and not response_buf:
            return RunResult(error="timeout: no response")

    finally:
        proc.kill()
        proc.wait()

    raw = strip_ansi(response_buf.decode("utf-8", errors="replace"))

    tps = 0.0
    m = re.search(r'Generation:\s*([\d,\.]+)\s*t/s', raw)
    if m:
        tps = float(m.group(1).replace(',', '.'))

    output = re.sub(r'\[\s*Prompt:.*?t/s\s*\]', '', raw, flags=re.DOTALL)
    output = output.strip().rstrip(">").strip()

    if tps == 0.0 and elapsed > 0:
        tps = round((len(output.split()) * 1.3) / elapsed, 1)

    return RunResult(output=output, tokens_per_sec=round(tps, 2), elapsed=round(elapsed, 2))


def score_quality(output, test):
    text = output.lower()
    if len(output.strip()) < 20:
        return 0, "слишком короткий ответ"
    for sign in test.get("bad_signs", []):
        if sign.lower() in text:
            return 0, f"плохой признак: «{sign}»"
    found = [kw for kw in test["keywords"] if kw.lower() in text]
    min_kw = test.get("min_keywords", 2)
    if len(found) >= len(test["keywords"]):
        return 3, f"все ключевые слова: {found}"
    elif len(found) >= min_kw:
        return 2, f"ключевые слова ({len(found)}/{len(test['keywords'])}): {found}"
    elif len(found) > 0:
        return 1, f"мало ключевых слов ({len(found)}/{len(test['keywords'])}): {found}"
    return 0, "ключевые слова не найдены"


@dataclass
class ModelResult:
    model: str
    scores: list = field(default_factory=list)
    speeds: list = field(default_factory=list)
    outputs: list = field(default_factory=list)

    @property
    def avg_quality(self):
        return round(statistics.mean(self.scores) if self.scores else 0, 2)
    @property
    def avg_speed(self):
        return round(statistics.mean(self.speeds) if self.speeds else 0, 1)
    @property
    def balanced(self):
        return round((self.avg_quality / 3.0) * (self.avg_speed ** 0.5), 2)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--llama-bin", default="llama-cli")
    parser.add_argument("--threads", type=int, default=6)
    parser.add_argument("--models-dir", default=MODELS_DIR)
    parser.add_argument("--models", nargs="+", default=MODELS)
    parser.add_argument("--output", default="benchmark_results_e2e.json")
    args = parser.parse_args()

    available = []
    for m in args.models:
        path = os.path.join(args.models_dir, m)
        if os.path.isfile(path):
            available.append((m, path))
        else:
            print(f"[SKIP] не найдена: {path}")

    if not available:
        print("[ERROR] Ни одной модели не найдено"); sys.exit(1)

    # Заранее получаем эмбеддинги и контексты для всех тестов
    print("Получение контекстов из Qdrant...")
    rag_contexts = {}
    for test in TEST_CASES:
        try:
            vector = get_embedding(test["question"])
            texts = search_qdrant(vector)
            rag_contexts[test["id"]] = texts
            print(f"  [{test['id']}] получено {len(texts)} чанков")
        except Exception as e:
            print(f"  [{test['id']}] ОШИБКА: {e}")
            rag_contexts[test["id"]] = []

    print(f"\n{'='*62}")
    print(f"  E2E RAG БЕНЧМАРК — ЮРИДИЧЕСКИЙ АССИСТЕНТ ASKA")
    print(f"{'='*62}")
    print(f"  Моделей: {len(available)}, тестов: {len(TEST_CASES)}, потоков: {args.threads}")
    print(f"  Контекст: реальный Qdrant ({QDRANT_LIMIT} чанка на запрос)")
    print(f"{'='*62}\n")

    all_results = []

    for model_name, model_path in available:
        short = model_name.replace(".gguf", "")
        result = ModelResult(model=short)
        print(f"\n▶ {short}")
        print(f"  {'ID':<4} {'Тема':<32} {'Q':>5} {'TPS':>7}  Ответ")
        print(f"  {'-'*4} {'-'*32} {'-'*5} {'-'*7}  {'-'*35}")

        for test in TEST_CASES:
            texts = rag_contexts.get(test["id"], [])
            if not texts:
                result.scores.append(0)
                result.speeds.append(0)
                result.outputs.append({
                    "test_id": test["id"], "score": 0,
                    "reason": "нет контекста из Qdrant",
                    "tps": 0, "elapsed": 0, "output": "",
                })
                print(f"  {test['id']:<4} {test['topic']:<32} {'☆☆☆':>5} {'0.0':>7}  [нет контекста]")
                continue

            prompt = build_prompt(texts, test["question"])
            run = run_llama(args.llama_bin, model_path, prompt,
                            n_predict=test["max_tokens"], threads=args.threads)

            if run.error:
                q, reason = 0, run.error
                tps, preview = 0.0, f"[ОШИБКА: {run.error}]"
            else:
                q, reason = score_quality(run.output, test)
                tps = run.tokens_per_sec
                preview = run.output[:60].replace('\n', ' ')

            result.scores.append(q)
            result.speeds.append(tps)
            result.outputs.append({
                "test_id": test["id"], "score": q, "reason": reason,
                "tps": tps, "elapsed": run.elapsed, "output": run.output,
                "context_chunks": len(texts),
            })

            stars = "★" * q + "☆" * (3 - q)
            print(f"  {test['id']:<4} {test['topic']:<32} {stars} {tps:>6.1f}  {preview}")

        print(f"\n  → Качество: {result.avg_quality}/3  |  Скорость: {result.avg_speed} t/s  |  Balanced: {result.balanced}")
        all_results.append(result)

    all_results.sort(key=lambda r: r.balanced, reverse=True)

    print(f"\n{'='*62}")
    print(f"  ИТОГИ")
    print(f"{'='*62}")
    print(f"  {'Модель':<40} {'Качество':>9} {'t/s':>7} {'Balanced':>9}")
    print(f"  {'-'*40} {'-'*9} {'-'*7} {'-'*9}")
    for i, r in enumerate(all_results):
        marker = " ◀ ЛУЧШАЯ" if i == 0 else ""
        print(f"  {r.model:<40} {r.avg_quality:>9.2f} {r.avg_speed:>7.1f} {r.balanced:>9.2f}{marker}")

    print(f"\n  Balanced = (quality/3) × √(t/s)")

    with open(args.output, "w", encoding="utf-8") as f:
        json.dump({
            "meta": {
                "llama_bin": args.llama_bin,
                "threads": args.threads,
                "qdrant_url": QDRANT_URL,
                "collection": COLLECTION,
                "chunks_per_query": QDRANT_LIMIT,
            },
            "results": [{"model": r.model, "avg_quality": r.avg_quality,
                         "avg_speed_tps": r.avg_speed, "balanced_score": r.balanced,
                         "details": r.outputs} for r in all_results]
        }, f, ensure_ascii=False, indent=2)

    print(f"\n  Результаты → {args.output}")
    print(f"{'='*62}")
    best = all_results[0]
    print(f"\n  РЕКОМЕНДАЦИЯ: {best.model}")
    print(f"  Balanced: {best.balanced} (качество {best.avg_quality}/3 при {best.avg_speed} t/s)\n")


if __name__ == "__main__":
    main()