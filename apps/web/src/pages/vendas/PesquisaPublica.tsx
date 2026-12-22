import "./pesquisa-publica.css";
import { type Schemas } from "@nitrous/api-client";
import { CheckCircle } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { ehStatus } from "../../lib/erro";
import { chamarPublico, clientePublico, linkSemDocumento } from "../../lib/publico";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { Spinner } from "../../ui/ui";

type Pesquisa = Schemas["PesquisaSatisfacaoPublica"];
const NOTAS = Array.from({ length: 11 }, (_, i) => i);

/** NPS-01: página que o cliente abre pelo link do e-mail (sem login). Uma pergunta (0 a 10) e um comentário opcional; nada da venda aparece. */
export function PesquisaPublica({ token }: { token: string }) {
  const q = useQuery({ queryKey: ["pesquisa-publica", token], retry: false, queryFn: () => chamarPublico(clientePublico.GET("/publico/satisfacao/{token}", { params: { path: { token } } })) });
  const [respondida, setRespondida] = useState<Pesquisa | null>(null);
  const [nota, setNota] = useState<number | null>(null);
  const [comentario, setComentario] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [aviso, setAviso] = useState("");
  const p = respondida ?? q.data ?? null;

  async function enviar() {
    if (nota === null || enviando) return;
    setEnviando(true);
    setAviso("");
    try {
      setRespondida(await chamarPublico(clientePublico.POST("/publico/satisfacao/{token}", { params: { path: { token } }, body: { nota, comentario: comentario.trim() || undefined } })));
    } catch (e) {
      setAviso(ehStatus(e, 429) ? "Muitas tentativas. Espere um pouco e envie de novo." : "Não foi possível enviar agora. Sua resposta continua aqui; tente de novo.");
    } finally {
      setEnviando(false);
    }
  }

  if (!p && estadoDaLista(q, false) === "erro" && !linkSemDocumento(q.error))
    return (
      <main className="pesquisa-pub">
        <ErroCarregar q={q} oque="a pesquisa" />
      </main>
    );
  if (!p && q.isError)
    return (
      <main className="pesquisa-pub">
        <div className="pesquisa-card" role="alert">
          <h1>Este link não existe ou já venceu.</h1>
          <p className="muted">Se o e-mail é recente, abra o link pelo próprio e-mail. Em caso de dúvida, fale com a loja.</p>
        </div>
      </main>
    );
  if (!p) return <Spinner />;
  if (p.respondida)
    return (
      <main className="pesquisa-pub">
        <div className="pesquisa-card pesquisa-obrigado" role="status">
          <CheckCircle className="pesquisa-ok" weight="fill" aria-hidden="true" />
          <h1>Obrigado pela sua resposta!</h1>
          <p className="muted">Sua opinião ajuda a {p.loja} a melhorar o atendimento.</p>
        </div>
      </main>
    );
  return (
    <main className="pesquisa-pub">
      <form className="pesquisa-card" onSubmit={(e) => { e.preventDefault(); void enviar(); }} data-testid="pesquisa-form">
        <div className="pesquisa-marca">{p.loja}</div>
        <h1 id="pesquisa-pergunta">Como foi sua compra?</h1>
        <p className="muted">De 0 a 10, qual a chance de você recomendar a {p.loja} a um amigo ou familiar?</p>
        <div className="pesquisa-notas" role="radiogroup" aria-labelledby="pesquisa-pergunta" data-testid="pesquisa-notas" {...radiosTeclado()}>
          {NOTAS.map((n) => (
            <button key={n} type="button" role="radio" aria-checked={nota === n} className={`pesquisa-nota ${nota === n ? "on" : ""}`} onClick={() => setNota(n)} data-testid={`pesquisa-nota-${n}`}>
              {n}
            </button>
          ))}
        </div>
        <div className="pesquisa-pontas" aria-hidden="true">
          <span>Nada provável</span>
          <span>Muito provável</span>
        </div>
        <label className="pesquisa-comentario">
          <span>Quer contar mais? (opcional)</span>
          <textarea rows={4} maxLength={1000} value={comentario} onChange={(e) => setComentario(e.target.value)} data-testid="pesquisa-comentario" />
        </label>
        {aviso && <div className="pesquisa-aviso" role="alert">{aviso}</div>}
        <button className="btn primary" type="submit" disabled={nota === null || enviando} data-testid="pesquisa-enviar">
          Enviar resposta
        </button>
      </form>
    </main>
  );
}
