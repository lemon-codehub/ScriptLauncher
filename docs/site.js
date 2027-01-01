const gallery = document.querySelector(".explore");
const preview = gallery.querySelector("#preview a");
const image = preview.querySelector("img");
const choices = gallery.querySelectorAll("button");
const desktop = document.querySelector(".screen img");

for (const button of choices) {
  button.addEventListener("click", () => {
    for (const item of choices) item.setAttribute("aria-pressed", item === button);
    const name = button.dataset.image;
    preview.href = "images/" + name + ".png";
    image.src = name === "mygo-desktop" ? desktop.currentSrc || desktop.src : "images/" + name + ".webp";
    image.alt = button.querySelector("strong").textContent.trim();
  });
}
