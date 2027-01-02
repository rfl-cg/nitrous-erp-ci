// CD-37: a pesquisa de satisfação do Nitrous (não é a «Satisfação» das lojas). Aparece só na página inicial, fora de venda, caixa e
// emissão; o servidor decide se há o que mostrar (uma resposta por pessoa, um pedido a cada 90 dias). Carregada sob demanda.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation } from "@tanstack/react-router";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { msgErroLocal } from "../lib/erro";
import { api, comRenovacao } from "../lib/session";
import { Button, useToast } from "../ui/ui";
import "./pesquisa-nitrous.css";

const NOTAS = Array.from({ length: 11 }, (_, i) => i);
const CHAVE = ["pesquisa-nitrous"] as const;

export default function PesquisaNitrous() {
  const naInicial = useLocation().pathname === "/";
  // erro-silencioso: pesquisa opcional do Nitrous; sem resposta não há cartão e a tela segue normal
  const { data } = useQuery({
    queryKey: CHAVE,
    enabled: naInicial,
    queryFn: () => comRenovacao(() => api.call(api.client.GET("/conta/pesquisa"))),
    staleTime: 10 * 60_000,
    retry: false,
  });
  const pesquisa = data?.pesquisa;
  return naInicial && pesquisa ? <Cartao key={pesquisa.id} id={pesquisa.id} pergunta={pesquisa.pergunta} /> : null;
}

function Cartao({ id, pergunta }: { id: string; pergunta: string }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [nota, setNota] = useState<number>();
  const [comentario, setComentario] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState<"responder" | "dispensar">();
  const exibida = useRef(false);
  const enviar = (acao: "exibida" | "responder" | "dispensar") =>
    api.call(api.client.POST("/conta/pesquisa/{id}", { params: { path: { id } }, body: { acao, ...(acao === "responder" ? { nota, comentario: comentario.trim() } : {}) } }));
  useEffect(() => {
    if (exibida.current) return;
    exibida.current = true;
    void enviar("exibida").catch(() => {}); // melhor-esforço: só marca o dia do pedido; responder ou «Agora não» grava de novo
  });
  async function concluir(acao: "responder" | "dispensar") {
    if (acao === "responder" && nota === undefined) return setErro("Selecione uma nota de 0 a 10.");
    setOcupado(acao);
    setErro("");
    try {
      await enviar(acao);
      if (acao === "responder") toast("Resposta enviada. Obrigado.");
      qc.setQueryData(CHAVE, {});
    } catch (e) {
      setErro(msgErroLocal(e, "Não foi possível registrar. Tente novamente."));
      setOcupado(undefined);
    }
  }
  return (
    <form className="pesq" aria-labelledby="pesq-t" noValidate onSubmit={(e: FormEvent) => { e.preventDefault(); void concluir("responder"); }}>
      <header><small>Pesquisa de satisfação do Nitrous</small><h2 id="pesq-t">{pergunta}</h2></header>
      <fieldset>
        <legend>Nota de 0 (a mais baixa) a 10 (a mais alta)</legend>
        <div className="pesq-notas">
          {NOTAS.map((n) => <label key={n}><input type="radio" name="pesq-nota" value={n} checked={nota === n} onChange={() => { setNota(n); setErro(""); }} />{n}</label>)}
        </div>
      </fieldset>
      <label className="pesq-com">Comentário (opcional)<textarea rows={2} maxLength={1000} value={comentario} onChange={(e) => setComentario(e.target.value)} /></label>
      {erro && <div className="pesq-erro" role="alert">{erro}</div>}
      <div className="pesq-pe">
        <span className="pesq-nota">A equipe do Nitrous recebe a nota, o comentário e o nome da empresa.</span>
        <button type="button" className="btn ghost" disabled={!!ocupado} onClick={() => void concluir("dispensar")}>Agora não</button>
        <Button type="submit" className="primary" carregando={ocupado === "responder"} disabled={ocupado === "dispensar"}>Enviar resposta</Button>
      </div>
    </form>
  );
}
