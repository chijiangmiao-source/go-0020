const state = { batchID: "", eventCursor: 0, certificateID: "" };
const consoleNode = document.querySelector("#console");

const calibrations = {
  pressure: "identity-v1",
  temperature: "identity-v1",
  humidity: "identity-v1",
  concentration: "identity-v1",
  pump: "identity-v1",
};

async function request(path, options = {}) {
  const response = await fetch(path, {
    ...options,
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
  });
  const body = await response.json();
  if (!response.ok) {
    const failure = body.error || { code: "http_error", message: response.statusText };
    throw new Error(`${failure.code}${failure.field ? ` · ${failure.field}` : ""}: ${failure.message}`);
  }
  return body;
}

function output(value) {
  consoleNode.textContent = typeof value === "string" ? value : JSON.stringify(value, null, 2);
}

function renderBatch(batch) {
  state.batchID = batch.id;
  document.querySelector("#batch-id").textContent = batch.id;
  document.querySelector("#stage").textContent = batch.stage;
  document.querySelector("#batch-version").textContent = batch.version;
}

async function refresh() {
  if (!state.batchID) return output("请先创建批次。");
  const batch = await request(`/api/v1/batches/${state.batchID}`);
  renderBatch(batch);
  output(batch);
}

document.querySelector("#batch-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const values = new FormData(event.currentTarget);
  try {
    const batch = await request("/api/v1/batches", {
      method: "POST",
      body: JSON.stringify({
        material_category: values.get("material_category"),
        load_count: Number(values.get("load_count")),
        recipe_version: "archive-paper-v1",
        calibration_versions: calibrations,
      }),
    });
    state.eventCursor = 0;
    renderBatch(batch);
    output(batch);
  } catch (error) { output(error.message); }
});

document.querySelector("#sample-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  if (!state.batchID) return output("请先创建批次。");
  const values = new FormData(event.currentTarget);
  try {
    const receipt = await request(`/api/v1/batches/${state.batchID}/samples`, {
      method: "POST",
      body: JSON.stringify({
        source: values.get("source"),
        sequence: Number(values.get("sequence")),
        window: Number(values.get("window")),
        observed_at: new Date().toISOString(),
        raw_value: Number(values.get("raw_value")),
        idempotency_key: crypto.randomUUID(),
        expected_version: Number(values.get("expected_version")),
      }),
    });
    event.currentTarget.elements.expected_version.value = receipt.window_version;
    output(receipt);
  } catch (error) { output(error.message); }
});

document.querySelector("#advance").addEventListener("click", async () => {
  if (!state.batchID) return output("请先创建批次。");
  try {
    const result = await request(`/api/v1/batches/${state.batchID}/advance`, { method: "POST" });
    renderBatch(result.batch);
    output(result);
  } catch (error) { output(error.message); await refresh().catch(() => {}); }
});

document.querySelector("#resume").addEventListener("click", async () => {
  if (!state.batchID) return output("请先创建批次。");
  try {
    const batch = await request(`/api/v1/batches/${state.batchID}/resume`, {
      method: "POST", body: JSON.stringify({ acknowledgement: "operator_confirmed" }),
    });
    renderBatch(batch); output(batch);
  } catch (error) { output(error.message); }
});

document.querySelector("#retest-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  if (!state.batchID) return output("请先创建批次。");
  const values = new FormData(event.currentTarget);
  try {
    output(await request(`/api/v1/batches/${state.batchID}/retests`, {
      method: "POST",
      body: JSON.stringify({ readings: [{
        point: values.get("point"), value: { value: Number(values.get("value")), unit: "mPH" },
      }] }),
    }));
  } catch (error) { output(error.message); }
});

document.querySelector("#release").addEventListener("click", async () => {
  if (!state.batchID) return output("请先创建批次。");
  try {
    const result = await request(`/api/v1/batches/${state.batchID}/release`, { method: "POST" });
    state.certificateID = result.certificate.id;
    output(result); await refresh();
  } catch (error) { output(error.message); }
});

document.querySelector("#events").addEventListener("click", async () => {
  if (!state.batchID) return output("请先创建批次。");
  try {
    const result = await request(`/api/v1/batches/${state.batchID}/events?after=${state.eventCursor}`);
    if (result.events.length) state.eventCursor = result.events.at(-1).sequence;
    output(result);
  } catch (error) { output(error.message); }
});

document.querySelector("#refresh").addEventListener("click", () => refresh().catch((error) => output(error.message)));
