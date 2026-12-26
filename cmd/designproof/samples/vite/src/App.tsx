import { useState } from "react";
import { Card } from "./Card";

interface Item {
  id: number;
  name: string;
}

const items: Item[] = [
  { id: 1, name: "Bread" },
  { id: 2, name: "Milk" },
];

export function App() {
  const [count, setCount] = useState(0);
  return (
    <main>
      <h1 id="title">Shopping</h1>
      <button id="count" onClick={() => setCount(count + 1)}>
        Clicked {count} times
      </button>
      <ul>
        {items.map((item) => (
          <li key={item.id} id={`item-${item.id}`}>
            {item.name}
          </li>
        ))}
      </ul>
      <Card title="Total">
        <em id="inside">2 things</em>
      </Card>
      <div id="raw" dangerouslySetInnerHTML={{ __html: "<b id='bold'>bold</b>" }} />
    </main>
  );
}
