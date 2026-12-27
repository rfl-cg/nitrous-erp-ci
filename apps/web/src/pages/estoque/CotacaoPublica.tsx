import { msgErroSimples, statusDe } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { CheckCircle } from "@phosphor-icons/react";
import { useEffect, useState } from "react";
import { brl } from "../../lib/format";
import { chamarPublico, clientePublico } from "../../lib/publico";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { Spinner } from "../../ui/ui";
import { dataBRd } from "./comum";
import { apiNum, n2, parseNum, qtd } from "../../lib/numeros";

/** Página que o fornecedor abre pelo link do e-mail, sem login, para responder os preços. */
export function CotacaoPublica({ token }: { token: string }) {
  const [c, setC] = useState<Schemas["CotacaoPublica"] | null>(null);
  const [erro, setErro] = useState("");
  const [valores, setValores] = useState<Record<string, string>>({});
  const [frete, setFrete] = useState("");
  const [prazo, setPrazo] = useState("");
  const [obs, setObs] = useState("");
  const [aviso, setAviso] = useState("");
  const [conflito, setConflito] = useState(false);
  const [removidos, setRemovidos] = useState<{ id: string; nome: string; preco: string }[]>([]);
  const [enviando, setEnviando] = useState(false);
  const [ok, setOk] = useState(false);
  const carregar = (d: Schemas["CotacaoPublica"]) => {
    setC(d);
    setValores(Object.fromEntries(d.itens.map((i) => [i.id, i.valor_unit ? n2(i.valor_unit) : ""])));
    setFrete(d.frete ? n2(d.frete) : "");
    setPrazo(d.prazo_entrega);
    setObs(d.sua_observacao);
  };
  useEffect(() => {
    // Uma resposta de um efeito já encerrado pode chegar depois que o fornecedor digitou.
    let ativo = true;
    // QUAL-47: por `chamarPublico`, como as outras páginas públicas. Antes, `r.data` vazio (um 500 também) dizia «não existe ou foi cancelado».
    chamarPublico(clientePublico.GET("/publico/cotacoes/{token}", { params: { path: { token } } }))
      .then((d) => {
        if (ativo) carregar(d);
      })
      .catch((e: unknown) => {
        if (!ativo) return;
        // 4xx (menos o 429 do limite de tentativas): o link em si não serve, tentar de novo não adianta; o resto (500, rede, resposta que não é da API) é passageiro.
        const s = statusDe(e);
        const semLink = s !== undefined && s >= 400 && s < 500 && s !== 429;
        setErro(semLink ? "Este link não existe mais ou expirou. Solicite um novo à loja." : "Não foi possível abrir a cotação. Tente novamente.");
      });
    return () => {
      ativo = false;
    };
  }, [token]);
  if (erro)
    return (
      <div className="pub">
        <div className="empty-card">
          <h3>{erro}</h3>
        </div>
      </div>
    );
  if (!c) return <Spinner />;
  const total = c.itens.reduce((s, i) => s + (parseNum(valores[i.id]) || 0) * (parseNum(i.quantidade) || 0), 0) + (parseNum(frete) || 0);
  const recarregar = async () => {
    setEnviando(true);
    try {
      const nova = await chamarPublico(clientePublico.GET("/publico/cotacoes/{token}", { params: { path: { token } } }));
      const anteriores = new Map(c.itens.map((item) => [item.id, item]));
      const ids = new Set(nova.itens.map((item) => item.id));
      setRemovidos((lista) => [
        ...lista,
        ...c.itens.filter((item) => !ids.has(item.id) && valores[item.id]).map((item) => ({ id: item.id, nome: item.nome, preco: valores[item.id] })),
      ]);
      setValores(Object.fromEntries(nova.itens.map((item) => {
        const anterior = anteriores.get(item.id);
        const precoAnterior = anterior?.valor_unit ? n2(anterior.valor_unit) : "";
        const precoDigitado = anterior && valores[item.id] !== precoAnterior;
        return [item.id, precoDigitado ? valores[item.id] : item.valor_unit ? n2(item.valor_unit) : ""];
      })));
      if (frete === (c.frete ? n2(c.frete) : "")) setFrete(nova.frete ? n2(nova.frete) : "");
      if (prazo === c.prazo_entrega) setPrazo(nova.prazo_entrega);
      if (obs === c.sua_observacao) setObs(nova.sua_observacao);
      setC(nova);
      setConflito(false);
      setAviso("Cotação atualizada. Confira os itens e os preços antes de enviar.");
    } catch {
      setAviso("Não foi possível recarregar a cotação. Sua resposta continua nesta página.");
    } finally {
      setEnviando(false);
    }
  };
  const responder = async () => {
    setEnviando(true);
    setAviso("");
    setOk(false);
    try {
      const r = await chamarPublico(
        clientePublico.PUT("/publico/cotacoes/{token}", {
          params: { path: { token } },
          body: { versao: c.atualizado_em, itens: c.itens.map((i) => ({ id: i.id, valor_unit: apiNum(valores[i.id]) })), frete: apiNum(frete), prazo_entrega: prazo, observacoes: obs },
        }),
      );
      carregar(r);
      setOk(true);
    } catch (e) {
      if (acaoDoConflito(e)) setConflito(true);
      setAviso(msgErroSimples(e, "Não foi possível enviar a resposta."));
    } finally {
      setEnviando(false);
    }
  };
  return (
    <div className="pub">
      <div className="pub-head">
        <div className="mark">{c.empresa.slice(0, 1).toUpperCase()}</div>
        <div>
          <b>{c.empresa}</b>
          <div className="muted" style={{ fontSize: 12.5 }}>
            Cotação de preços nº {c.numero} · {dataBRd(c.data)}
            {c.prazo && ` · receber até ${dataBRd(c.prazo)}`}
          </div>
        </div>
      </div>
      <h1 style={{ fontSize: 22, margin: "0 0 6px" }}>Olá, {c.fornecedor}!</h1>
      <p className="muted" style={{ marginTop: 0 }}>Informe o preço unitário de cada item. Deixe em branco o que você não tiver.</p>
      {c.observacoes && <div className="note">{c.observacoes}</div>}
      {ok && (
        <div className="note" style={{ background: "var(--success-bg)", color: "var(--success)" }} data-testid="resposta-ok">
          <CheckCircle className="ic" /> Resposta enviada. Agradecemos. É possível corrigir e enviar novamente enquanto a cotação estiver aberta.
        </div>
      )}
      {aviso && (
        <div className="note warn" role="status">
          {aviso} {conflito && <button type="button" className="btn" onClick={recarregar} disabled={enviando}>Recarregar</button>}
        </div>
      )}
      {removidos.length > 0 && (
        <div className="note">
          Preços digitados para itens removidos
          <ul>{removidos.map((item) => <li key={item.id}>{item.nome} · {n2(item.preco) ? `R$ ${n2(item.preco)}` : item.preco}</li>)}</ul>
        </div>
      )}
      {c.fechada && <div className="note warn">Esta cotação já foi encerrada pelo comprador.</div>}
      <div className="table-wrap">
        <table aria-label="Itens a precificar" className="itab linhas-cartoes">
          <thead>
            <tr>
              <th>Item</th>
              <th className="r">Quantidade</th>
              <th className="r">Preço unitário</th>
              <th className="r">Total</th>
            </tr>
          </thead>
          <tbody>
            {c.itens.map((i) => (
              <tr key={i.id}>
                <td className="nome" data-label="Item">
                  <b>{i.nome}</b>
                  {i.detalhes && <small>{i.detalhes}</small>}
                </td>
                <td className="r num" data-label="Quantidade">
                  {qtd(i.quantidade)} {i.unidade}
                </td>
                <td className="r" data-label="Preço unitário">
                  <input className="cell num" inputMode="decimal" value={valores[i.id] ?? ""} disabled={c.fechada || enviando} onChange={(e) => setValores({ ...valores, [i.id]: e.target.value })} onBlur={(e) => e.target.value && setValores({ ...valores, [i.id]: n2(e.target.value) })} aria-label={`Preço de ${i.nome}`} />
                </td>
                <td className="r num" data-label="Total">{valores[i.id] ? brl((parseNum(valores[i.id]) || 0) * (parseNum(i.quantidade) || 0)) : "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="fgrid g4" style={{ marginTop: 16 }}>
        <div className="f">
          <span>Frete</span>
          <div className="money">
            <i>R$</i>
            <input className="num" inputMode="decimal" value={frete} disabled={c.fechada || enviando} onChange={(e) => setFrete(e.target.value)} aria-label="Frete" />
          </div>
        </div>
        <div className="f">
          <span>Prazo de entrega</span>
          <input type="date" value={prazo} disabled={c.fechada || enviando} onChange={(e) => setPrazo(e.target.value)} aria-label="Prazo de entrega" />
        </div>
        <div className="f s2">
          <span>Observações</span>
          <input value={obs} disabled={c.fechada || enviando} onChange={(e) => setObs(e.target.value)} placeholder="Condição de pagamento, validade da proposta…" aria-label="Observações" />
        </div>
      </div>
      <div className="savebar" style={{ marginLeft: 0, marginTop: 20 }}>
        <span className="muted">
          Total da proposta <b className="num">{brl(total)}</b>
        </span>
        <div className="actions">
          <button className="btn primary" onClick={responder} disabled={enviando || c.fechada || conflito} data-testid="enviar-resposta">
            {enviando ? "Enviando…" : c.respondido_em ? "Atualizar resposta" : "Enviar resposta"}
          </button>
        </div>
      </div>
    </div>
  );
}
