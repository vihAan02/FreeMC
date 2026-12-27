const button = document.querySelector("#copy"), says = button.textContent;
button.addEventListener("click", async () => {
  const box = document.querySelector("#prompt");
  try { await navigator.clipboard.writeText(box.textContent); button.textContent = "Copied"; } catch { getSelection().selectAllChildren(box); button.textContent = "Press Ctrl or Cmd and C"; }
  setTimeout(() => (button.textContent = says), 2500);
});
