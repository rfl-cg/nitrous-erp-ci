import { msgErroSimples } from "../../lib/erro";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { ChatCircleText, Copy } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useAcaoUnicaDaTela } from "../../lib/estado-da-tela";
import { brl, dataHoraBR, plural } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { Spinner, useToast } from "../../ui/ui";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { useCopiar } from "../../ui/useCopiar";
import "../cobranca.css";
import { EnviarPortalCliente } from "../cadastros/PortalClienteEnvio";

const CANAL: Record<string, string> = { email: "E-mail da régua", whatsapp_manual: "WhatsApp (manual)", manual: "Contato" };

/** Aba «Cobrança» da conta a receber (OE-17): encargos de hoje, saída da cobrança automática, mensagem pronta, WhatsApp manual e histórico. */
export function CobrancaConta({ id }: { id: string }) {
  const [copiarComAviso] = useCopiar();
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const [obs, setObs] = useState("");
  const chave = ["cobranca-conta", id];
  const q = useQuery({ queryKey: chave, queryFn: () => api.call(api.client.GET("/financeiro/cobranca/contas/{id}", { params: { path: { id } } })) });
  const podeEditar = can("financeiro.receber.editar");
  const recarregar = () => qc.invalidateQueries({ queryKey: chave });

  const data = q.data;
  const { executar: registrar, ocupado: registrando } = useAcaoUnicaDaTela(`fin-cobranca-reg:${id}`, async (canal: "whatsapp_manual" | "manual", observacao?: string) => {
    try {
      await api.call(api.client.POST("/financeiro/cobranca/contas/{id}/contatos", { params: { path: { id } }, body: { canal, observacao } }));
      setObs("");
      await recarregar();
    } catch (e) {
      toast(msgErroSimples(e));
    }
  });
  const { executar: alternarSaida, ocupado: alternando } = useAcaoUnicaDaTela(`fin-cobranca-saida:${id}`, async () => {
    if (!data?.cliente_id) return;
    try {
      await api.call(api.client.PUT("/financeiro/cobranca/clientes/{id}/saida", { params: { path: { id: data.cliente_id } }, body: { sair: !data.saiu_da_cobranca, versao: data.atualizado_em } }));
      toast(data.saiu_da_cobranca ? "O cliente voltará a receber a cobrança automática." : "O cliente não receberá mais a cobrança automática.");
      await recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro", acaoDoConflito(e, recarregar));
    }
  });
  if (q.isPending) return <Spinner />;
  // TD-ERRO-LISTAS-d: o erro ganha o motivo e o «Tentar de novo» (antes só o título)
  if (!data) return <ErroCarregar q={q} oque="a cobrança" />;
  const copiar = () => copiarComAviso(data.mensagem_sugerida, { ok: "Mensagem copiada.", falha: "Não foi possível copiar. Selecione o texto e copie.", erro: false });
  const e = data.encargos;

  return (
    <div className="fsec" data-testid="cobranca-conta">
      <header>
        <h2>Cobrança</h2>
        <p>{data.regua_ativa ? "A régua de lembretes está ativada nesta loja." : "A régua de lembretes está desativada nesta loja (Configurações › Cobrança)."}</p>
      </header>
      {e.aplicavel ? (
        <p data-testid="cobranca-encargos">
          Se for paga hoje ({e.dias_atraso} {plural(e.dias_atraso, "dia", "dias")} de atraso): multa <b className="num">{brl(e.multa)}</b> + juros <b className="num">{brl(e.juros)}</b> ={" "}
          <b className="num">{brl(e.total)}</b>.
        </p>
      ) : (
        <p className="muted">{e.motivo}</p>
      )}
      <p>
        Cliente: <b>{data.cliente_nome || "—"}</b>
        {data.cliente_id && !data.tem_email && <span className="muted"> · sem e-mail cadastrado</span>}
        {data.saiu_da_cobranca && (
          <span className="muted" data-testid="cobranca-saiu">
            {" "}· fora da cobrança automática{data.motivo_saida ? ` (${data.motivo_saida})` : ""}
          </span>
        )}
      </p>
      {data.cliente_id && (
        <div className="addrow" style={{ marginBottom: 8 }}>
          <EnviarPortalCliente clienteId={data.cliente_id} nome={data.cliente_nome || "Cliente"} lancamentoId={id} />
        </div>
      )}
      {podeEditar && data.cliente_id && (
        <button className="btn" onClick={alternarSaida} disabled={alternando} data-testid="cobranca-alternar">
          {data.saiu_da_cobranca ? "Voltar a cobrar este cliente" : "Não cobrar este cliente automaticamente"}
        </button>
      )}
      <h3 style={{ margin: "16px 0 6px", fontSize: 14 }}>Mensagem sugerida</h3>
      <textarea rows={5} readOnly value={data.mensagem_sugerida} aria-label="Mensagem sugerida" style={{ width: "100%" }} />
      <div className="addrow cobranca-contato" style={{ marginTop: 8 }}>
        <button className="btn" onClick={copiar}>
          <Copy size={16} /> Copiar mensagem
        </button>
        {data.whatsapp_link && (
          <a className="btn" href={data.whatsapp_link} target="_blank" rel="noopener noreferrer" onClick={() => podeEditar && void registrar("whatsapp_manual", "Link do WhatsApp aberto")} data-testid="cobranca-whatsapp">
            <ChatCircleText size={16} /> Abrir no WhatsApp
          </a>
        )}
      </div>
      {podeEditar && (
        <div className="addrow cobranca-contato" style={{ marginTop: 8 }}>
          <input className="mini cobranca-obs" value={obs} onChange={(ev) => setObs(ev.target.value)} placeholder="Registre um contato realizado (ligação, visita…)" aria-label="Observação do contato" maxLength={300} />
          <button className="btn" onClick={() => registrar("manual", obs)} disabled={registrando} data-testid="cobranca-registrar">
            Registrar contato
          </button>
        </div>
      )}
      <h3 style={{ margin: "16px 0 6px", fontSize: 14 }}>Histórico de cobrança</h3>
      {data.historico.length === 0 ? (
        <p className="muted">Nenhum lembrete ou contato ainda.</p>
      ) : (
        <ul className="fin-timeline" data-testid="cobranca-historico">
          {data.historico.map((h) => (
            <li key={h.id} className={h.status === "ignorado" ? "mau" : "ok"}>
              {CANAL[h.canal] ?? h.canal}
              {h.passo_dias !== undefined && h.passo_dias !== null ? ` · passo ${h.passo_dias > 0 ? `D+${h.passo_dias}` : h.passo_dias < 0 ? `D${h.passo_dias}` : "D0"}` : ""}
              {h.status === "ignorado" ? " · não enviado" : ""}
              {h.assunto ? ` · «${h.assunto}»` : ""}
              <small>
                {[h.motivo, h.destinatario, h.ator, dataHoraBR(h.criado_em)].filter(Boolean).join(" · ")}
              </small>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
