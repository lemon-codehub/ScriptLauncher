const gallery = document.querySelector(".explore");
const preview = gallery.querySelector("#preview a");
const image = preview.querySelector("img");
const choices = gallery.querySelectorAll("button");

for (const button of choices) {
  button.addEventListener("click", () => {
    for (const item of choices) item.setAttribute("aria-pressed", item === button);
    const src = "images/" + button.dataset.image + ".png";
    preview.href = src;
    image.src = src;
    image.alt = button.querySelector("strong").textContent.trim();
  });
}
