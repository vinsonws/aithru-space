export async function errorText(response) {
  const text = await response.text();
  try {
    const { error } = JSON.parse(text);
    if (error?.message) return error.message + (error.requestId ? " · " + error.requestId : "");
  } catch { /* Non-JSON response from an intermediary. */ }
  return text.trim();
}
