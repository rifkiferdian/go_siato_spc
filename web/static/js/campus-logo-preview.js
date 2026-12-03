document.addEventListener("DOMContentLoaded", () => {
  const input = document.getElementById("campus-logo-input");
  const preview = document.getElementById("campus-logo-preview");
  const placeholder = document.getElementById("campus-logo-placeholder");
  const filename = document.getElementById("campus-logo-name");
  const feedback = document.getElementById("campus-logo-feedback");
  const remove = document.getElementById("campus-logo-remove");
  if (!input || !preview) return;

  const original = preview.getAttribute("src");
  let objectURL;
  const showFeedback = (message, error = false) => {
    feedback.textContent = message;
    feedback.classList.toggle("hidden", !message);
    feedback.classList.toggle("text-red-600", error);
    feedback.classList.toggle("text-emerald-700", !error);
  };
  const resetPreview = () => {
    if (objectURL) URL.revokeObjectURL(objectURL);
    objectURL = undefined;
    if (original && !remove?.checked) {
      preview.src = original;
      preview.classList.remove("hidden");
      placeholder.classList.add("hidden");
      filename.textContent = "Logo saat ini";
    } else {
      preview.removeAttribute("src");
      preview.classList.add("hidden");
      placeholder.classList.remove("hidden");
      filename.textContent = remove?.checked ? "Logo akan dihapus" : "Belum ada berkas dipilih";
    }
  };
  input.addEventListener("change", () => {
    const file = input.files?.[0];
    if (!file) { resetPreview(); showFeedback(""); return; }
    if (!(["image/png", "image/jpeg", "image/webp"].includes(file.type)) || file.size > 1024 * 1024) {
      input.value = "";
      resetPreview();
      showFeedback("Gunakan PNG, JPG, atau WebP dengan ukuran maksimal 1 MB.", true);
      return;
    }
    if (objectURL) URL.revokeObjectURL(objectURL);
    objectURL = URL.createObjectURL(file);
    preview.src = objectURL;
    preview.classList.remove("hidden");
    placeholder.classList.add("hidden");
    filename.textContent = file.name;
    if (remove) remove.checked = false;
    showFeedback("Logo baru siap disimpan.");
  });
  remove?.addEventListener("change", () => {
    if (remove.checked) input.value = "";
    resetPreview();
    showFeedback(remove.checked ? "Logo akan dihapus setelah Anda menyimpan." : "");
  });
  window.addEventListener("pagehide", () => { if (objectURL) URL.revokeObjectURL(objectURL); });
});
