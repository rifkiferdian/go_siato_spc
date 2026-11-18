(() => {
  document.querySelectorAll('[data-rupiah-input]').forEach((field) => {
    // Keep a canonical decimal value for the server; only the display is localized.
    const stored = document.createElement('input');
    stored.type = 'hidden';
    stored.name = field.name;
    stored.value = field.value;
    field.removeAttribute('name');
    field.type = 'text';
    field.inputMode = 'decimal';
    field.removeAttribute('min');
    field.removeAttribute('step');
    field.autocomplete = 'off';
    field.after(stored);

    const format = (value) => {
      const [whole, fraction] = value.split(',');
      const grouped = whole.replace(/^0+(?=\d)/, '').replace(/\B(?=(\d{3})+(?!\d))/g, '.');
      return grouped + (fraction === undefined ? '' : ',' + fraction);
    };
    const initialDisplay = stored.value.replace('.', ',');
    field.value = format(initialDisplay);
    let lastDisplay = field.value;
    let lastCaret = field.value.length;

    field.addEventListener('beforeinput', (event) => {
      lastCaret = field.selectionStart ?? field.value.length;
      if (event.data && /[^\d.,]/.test(event.data)) event.preventDefault();
    });
    field.addEventListener('paste', (event) => {
      const pasted = event.clipboardData?.getData('text') ?? '';
      if (!/^\d[\d.]*(,\d{0,2})?$/.test(pasted)) event.preventDefault();
    });

    field.addEventListener('input', () => {
      const value = field.value;
      const caret = field.selectionStart ?? value.length;
      const significantBefore = value.slice(0, caret).replace(/[^\d,]/g, '').length;
      const cleaned = value.replace(/\./g, '');
      // Restore the previous amount for invalid edits, including drop/autofill.
      if (!/^\d*(,\d{0,2})?$/.test(cleaned)) {
        field.value = lastDisplay;
        field.setSelectionRange(lastCaret, lastCaret);
        return;
      }
      field.setCustomValidity('');
      stored.value = cleaned === '' || cleaned === ',' ? '' : cleaned.replace(',', '.');
      field.value = format(cleaned);
      let position = 0;
      let count = 0;
      while (position < field.value.length && count < significantBefore) {
        if (/[\d,]/.test(field.value[position])) count++;
        position++;
      }
      field.setSelectionRange(position, position);
      lastDisplay = field.value;
      lastCaret = position;
      if (cleaned === ',') field.setCustomValidity('Masukkan nominal rupiah yang valid.');
    });

    field.form?.addEventListener('reset', () => {
      // The browser restores default values after the reset event.
      setTimeout(() => {
        stored.value = stored.defaultValue;
        field.value = format(initialDisplay);
        lastDisplay = field.value;
        lastCaret = field.value.length;
        field.setCustomValidity('');
      }, 0);
    });
    stored.defaultValue = stored.value;
  });
})();
