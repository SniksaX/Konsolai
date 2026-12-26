import type { ReactNode } from "react";

export function Card({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h2 id="card-title">{title}</h2>
      {children}
    </section>
  );
}
