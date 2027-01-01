import { Vazio } from "../ui";

// Tela de uma área do console que ainda não foi entregue: cada área troca o seu arquivo pela tela própria.
export function AreaIndisponivel({ id, titulo, texto }: { id: string; titulo: string; texto: string }) {
  return (
    <section className="scr" aria-labelledby={`h-${id}`}>
      <div className="page-head">
        <h1 id={`h-${id}`}>{titulo}</h1>
      </div>
      <div className="card"><div className="card-b"><Vazio titulo="Área ainda não disponível" texto={texto} /></div></div>
    </section>
  );
}
