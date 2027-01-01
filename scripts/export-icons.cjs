// Optional asset refresh using the versions pinned in the legacy frontend.
const path = require("node:path");
const deps = path.resolve(__dirname, "../frontend/node_modules");
const lucide = require(deps + "/lucide-react");
const emojis = locale => Object.values(require(deps + "/emoji-picker-react/src/data/emojis" + locale + ".json").emojis).flat();
if (process.argv[2] === "emoji") {
  const zh = new Map(emojis("-zh").map(item => [item.u, item.n]));
  for (const {u,n} of emojis("")) {
    const glyph = String.fromCodePoint(...u.split("-").map(code => parseInt(code,16)));
    console.log(glyph + "\t" + [...n, ...(zh.get(u) || [])].join(" "));
  }
} else {
  const icons = {...lucide.icons, Code2:lucide.Code2, Globe2:lucide.Globe2};
  for (const name of Object.keys(icons).sort()) {
    const paths = icons[name].render({},null).props.iconNode.map(([tag,{key,...props}]) =>
      "<" + tag + " " + Object.entries(props).map(([k,v]) => k + '="' + v + '"').join(" ") + "/>");
    console.log(name + "\t" + paths.join(""));
  }
}
