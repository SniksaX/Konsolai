const list = document.getElementById("list");
for (const name of ["one", "two"]) {
  const item = document.createElement("li");
  item.id = name;
  item.textContent = name;
  list.append(item);
}
document.getElementById("made").innerHTML =
  "<span id='written'>written by a script</span>";
