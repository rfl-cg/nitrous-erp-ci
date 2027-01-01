import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { api, session } from "../lib/session";
import { brl } from "../lib/format";
import { VALOR_OCULTO } from "../ui/Protegido";
import { Field, Input } from "../ui/ui";
import { AuthLayout } from "./Auth";

export function AprovacaoLink() {
  const [link, abrir] = useState(() => ({ token: location.hash.slice(1), vez: 0 }));
  // Retire o segredo do histórico. Outro link aberto na mesma aba exige nova consulta,
  // mesmo se o texto do link for igual. A chave do cache nunca contém o segredo.
  useEffect(() => {
    const limpar = () => history.replaceState(history.state, "", location.pathname + location.search);
    const novoLink = () => {
      const token = location.hash.slice(1);
      if (!token) return;
      limpar();
      abrir(anterior => ({ token, vez: anterior.vez + 1 }));
    };
    if (location.hash) limpar();
    window.addEventListener("hashchange", novoLink);
    return () => window.removeEventListener("hashchange", novoLink);
  }, []);
  return <PedidoDoLink key={link.vez} {...link} />;
}

function PedidoDoLink({ token, vez }: { token: string; vez: number }) {
  const [codigo, codigoDe] = useState("");
  const [motivo, motivoDe] = useState("");
  const [ocupada, ocupar] = useState(false);
  const [erro, avisar] = useState("");
  const [fim, concluir] = useState(false);
  // acao-sem-aviso:ok quem chama trata a recusa: a consulta mostra «Link indisponível» e decidir avisa na própria tela
  const enviar = async (acao: "consultar" | "aprovar" | "rejeitar") => {
    const r = await api.fetch(new Request("/v1/aprovacoes/link", {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ token, acao, codigo, motivo }),
    }));
    if (!r.ok) throw new Error("Link indisponível");
    return r.json() as Promise<{ tipo: string; alvo_numero: number; valor: string; loja_nome: string; teto?: string; teto_resumo?: string; valor_oculto?: boolean }>;
  };
  const q = useQuery({
    queryKey: ["pedido-do-link", vez], retry: false, gcTime: 0, refetchOnWindowFocus: false,
    queryFn: async () => (await session.restore()) ? enviar("consultar") : null,
  });
  const decidir = async (acao: "aprovar" | "rejeitar") => {
    ocupar(true);
    avisar("");
    try {
      await enviar(acao);
      concluir(true);
    } catch {
      avisar("Não foi possível registrar a decisão. Confira o código e a validade do pedido.");
    } finally {
      codigoDe("");
      ocupar(false);
    }
  };
  if (fim) return <AuthLayout title="Decisão registrada" sub="Você pode fechar esta página."><Link to="/">Voltar ao início</Link></AuthLayout>;
  if (!q.data) return <AuthLayout title="Pedido de aprovação" sub={q.isPending ? "Consultando pedido…" : q.isError ? "Link indisponível ou vencido." : "Entre com sua conta e abra o link novamente."}>
    {!q.isPending && <Link className="btn primary big" to="/login">Entrar</Link>}
  </AuthLayout>;
  const p = q.data;
  return <AuthLayout title="Pedido de aprovação" sub={p.loja_nome}>
    <div style={{ display: "grid", gap: 16, overflowWrap: "anywhere" }}>
      <strong>{p.tipo === "exportacao" ? `Exportação de ${Number(p.valor)} linhas` : `${p.tipo} ${p.alvo_numero} · ${p.valor_oculto ? VALOR_OCULTO : brl(p.valor)}`}</strong>
      {p.teto && <p>A aprovação libera o limite: {p.teto}.</p>}
      {p.teto_resumo && <p>{p.teto_resumo}</p>}
      <Field label="Código do autenticador, se exigido"><Input inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={codigo} onChange={e => codigoDe(e.target.value)} /></Field>
      <Field label="Motivo da rejeição"><Input maxLength={300} value={motivo} onChange={e => motivoDe(e.target.value)} /></Field>
      {erro && <p role="alert">{erro}</p>}
      <button className="btn primary big" disabled={ocupada} onClick={() => decidir("aprovar")}>Aprovar</button>
      <button className="btn big" disabled={ocupada || !motivo.trim()} onClick={() => decidir("rejeitar")}>Rejeitar</button>
    </div>
  </AuthLayout>;
}
