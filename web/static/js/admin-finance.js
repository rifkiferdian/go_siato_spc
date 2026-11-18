document.addEventListener("DOMContentLoaded", () => {
  const confirmationForms = [...new Set([
    ...document.querySelectorAll("form[data-confirm], form[action$='/delete']"),
    ...[...document.querySelectorAll("button[data-confirm]")].map((button) => button.form).filter(Boolean)
  ])];
  confirmationForms.forEach((form) => {
    form.addEventListener("submit", async (event) => {
      if (form.dataset.confirmed === "true") return;
      event.preventDefault();
      event.stopImmediatePropagation();
	  const submitter = event.submitter;

      const legacyConfirmation = form.getAttribute("onsubmit")?.match(/confirm\(['\"](.+?)['\"]\)/)?.[1];
	  const message = submitter?.dataset.confirm || form.dataset.confirm || legacyConfirmation || "Data yang dipilih akan dihapus secara permanen.";
	  const requireReason = form.dataset.reasonRequired === "true";
      if (typeof window.Swal === "undefined") {
		if (window.confirm(message)) {
		  if (requireReason) {
			const reason = window.prompt("Alasan tindakan ini wajib diisi:");
			if (!reason?.trim()) return;
			const input = document.createElement("input");
			input.type = "hidden";
			input.name = "reason";
			input.value = reason.trim();
			form.append(input);
		  }
		  form.dataset.confirmed = "true";
		  submitter && form.requestSubmit ? form.requestSubmit(submitter) : form.submit();
		}
        return;
      }

      const result = await window.Swal.fire({
		title: submitter?.dataset.confirmTitle || form.dataset.confirmTitle || "Hapus data?",
        text: message,
        icon: "warning",
        showCancelButton: true,
		confirmButtonText: submitter?.dataset.confirmButton || form.dataset.confirmButton || "Ya, hapus",
        cancelButtonText: "Batal",
		confirmButtonColor: submitter?.dataset.confirmColor || form.dataset.confirmColor || "#7c3aed",
        cancelButtonColor: "#64748b",
        reverseButtons: true,
        focusCancel: true,
		input: requireReason ? "textarea" : undefined,
		inputLabel: requireReason ? "Alasan tindakan" : undefined,
		inputPlaceholder: requireReason ? "Tuliskan alasan secara singkat..." : undefined,
		inputValidator: requireReason ? (value) => !value?.trim() && "Alasan wajib diisi." : undefined,
        customClass: { popup: "siato-swal-popup" }
      });

      if (result.isConfirmed) {
		if (requireReason) {
		  const input = document.createElement("input");
		  input.type = "hidden";
		  input.name = "reason";
		  input.value = result.value.trim();
		  form.append(input);
		}
        form.dataset.confirmed = "true";
		submitter && form.requestSubmit ? form.requestSubmit(submitter) : form.submit();
      }
    }, true);
  });

  const assignmentForm = document.querySelector("#generate-batch");
  if (assignmentForm) {
    const checkboxes = [...document.querySelectorAll('input[name="selected_student_ids"][form="generate-batch"]')];
    const studentOutput = assignmentForm.querySelector("[data-selected-students]");
    const invoiceOutput = assignmentForm.querySelector("[data-selected-invoices]");
    const totalOutput = assignmentForm.querySelector("[data-selected-total]");
    const refreshAssignmentPreview = () => {
      const selected = checkboxes.filter((checkbox) => checkbox.checked).length;
      const schedules = Number(invoiceOutput?.dataset.schedules || 0);
      const scheduleAmount = Number(totalOutput?.dataset.scheduleAmount || 0);
      if (studentOutput) studentOutput.textContent = String(selected);
      if (invoiceOutput) invoiceOutput.textContent = String(selected * schedules);
      if (totalOutput) totalOutput.textContent = new Intl.NumberFormat("id-ID", { style: "currency", currency: "IDR", maximumFractionDigits: 0 }).format(selected * scheduleAmount);
    };
    checkboxes.forEach((checkbox) => checkbox.addEventListener("change", refreshAssignmentPreview));
    refreshAssignmentPreview();
  }

  const individualCombinedButton = document.querySelector("[data-individual-combined-submit]");
  if (individualCombinedButton?.form) {
    const form = individualCombinedButton.form;
    const policy = form.querySelector('select[name="billing_policy_id"]');
    const status = form.querySelector('select[name="status"]');
    const countOutput = form.querySelector("[data-individual-invoice-count]");
    const totalOutput = form.querySelector("[data-individual-invoice-total]");
    const help = form.querySelector("[data-individual-invoice-help]");
    const refreshIndividualPreview = () => {
      const option = policy?.selectedOptions?.[0];
      const count = Number(option?.dataset.scheduleCount || 0);
      const amount = Number(option?.dataset.scheduleAmount || 0);
	  const policyIsActive = option?.dataset.isActive === "true";
      const isActive = !status || status.value === "ACTIVE";
      if (countOutput) countOutput.textContent = String(count);
      if (totalOutput) totalOutput.textContent = new Intl.NumberFormat("id-ID", { style: "currency", currency: "IDR", maximumFractionDigits: 0 }).format(amount);
	  individualCombinedButton.disabled = count === 0 || !isActive || !policyIsActive;
      individualCombinedButton.classList.toggle("cursor-not-allowed", individualCombinedButton.disabled);
      individualCombinedButton.classList.toggle("opacity-50", individualCombinedButton.disabled);
      if (help) {
        help.textContent = !policy?.value
          ? "Pilih kebijakan pembayaran untuk melihat pratinjau."
		  : !policyIsActive
		    ? "Kebijakan pembayaran tidak aktif."
		    : count === 0
            ? "Kebijakan belum mempunyai jadwal pembayaran."
            : !isActive
              ? "Ubah status menjadi Aktif untuk langsung membuat tagihan."
              : `${count} tagihan akan langsung dibuat sesuai jadwal pembayaran.`;
      }
    };
    policy?.addEventListener("change", refreshIndividualPreview);
    status?.addEventListener("change", refreshIndividualPreview);
    refreshIndividualPreview();
  }

  const dropdowns = [...document.querySelectorAll("[data-admin-dropdown]")];
  document.addEventListener("click", (event) => {
    dropdowns.forEach((dropdown) => {
      if (!dropdown.contains(event.target)) dropdown.removeAttribute("open");
    });
  });

  const markRead = document.querySelector("[data-mark-notifications-read]");
  markRead?.addEventListener("click", () => {
    document.querySelectorAll("[data-unread-notification]").forEach((item) => item.classList.remove("bg-violet-50/60"));
    document.querySelectorAll("[data-unread-dot]").forEach((dot) => dot.remove());
    const count = document.querySelector("[data-notification-count]");
    if (count) count.remove();
    const label = document.querySelector("[data-unread-label]");
    if (label) label.textContent = "Semua sudah dibaca";
  });

  const currentPath = window.location.pathname;
  const sidebarLinks = [...document.querySelectorAll("aside nav a[href]")];
  sidebarLinks.forEach((link) => {
    const href = link.getAttribute("href");
    if (!href || href === "#") return;
    const active = href === "/dashboard" ? currentPath === href : currentPath === href || currentPath.startsWith(`${href}/`);
    if (href === "/dashboard" && !active) {
      link.classList.remove("bg-[#8e1a8e]", "font-bold", "text-white", "shadow-[0_5px_10px_rgba(147,32,147,.22)]");
      link.classList.add("text-[#173254]", "hover:bg-[#fbf3fb]", "hover:text-[#800080]");
      link.querySelector("span.absolute")?.classList.add("hidden");
    }
    if (active && href !== "/dashboard") {
      link.classList.add("bg-violet-50", "font-bold", "text-violet-800");
      link.setAttribute("aria-current", "page");
      const group = link.closest("details");
      if (group) {
        group.open = true;
        const summary = group.querySelector(":scope > summary");
        group.dataset.active = "true";
        summary?.setAttribute("aria-current", "true");
      }
    }
  });

  if (currentPath === "/users") {
    document.querySelectorAll("main table tbody tr").forEach((row, index) => {
      const numberCell = row.querySelector("td");
      if (numberCell) numberCell.textContent = String(index + 1);
    });
  }

  const permissionCheckboxes = [...document.querySelectorAll("[data-permission-checkbox]")];
  const selectAllPermissions = document.querySelector("[data-select-all-permissions]");
  const selectedPermissionCount = document.querySelector("[data-selected-permission-count]");
  const refreshPermissionState = () => {
    const selected = permissionCheckboxes.filter((checkbox) => checkbox.checked).length;
    if (selectedPermissionCount) selectedPermissionCount.textContent = String(selected);
    if (selectAllPermissions) {
      const allSelected = permissionCheckboxes.length > 0 && selected === permissionCheckboxes.length;
      selectAllPermissions.textContent = allSelected ? "Batalkan Semua" : "Pilih Semua";
    }
  };
  permissionCheckboxes.forEach((checkbox) => checkbox.addEventListener("change", refreshPermissionState));
  selectAllPermissions?.addEventListener("click", () => {
    const shouldSelect = permissionCheckboxes.some((checkbox) => !checkbox.checked);
    permissionCheckboxes.forEach((checkbox) => { checkbox.checked = shouldSelect; });
    refreshPermissionState();
  });
  refreshPermissionState();

  document.addEventListener("keydown", (event) => {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
      event.preventDefault();
      document.querySelector('input[type="search"]')?.focus();
    }
  });
});
