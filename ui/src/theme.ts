// Runs before the first paint so that the chosen theme never flashes.
const theme = localStorage.getItem("gophish.theme");
if (theme && theme !== "system") document.documentElement.dataset.theme = theme;
