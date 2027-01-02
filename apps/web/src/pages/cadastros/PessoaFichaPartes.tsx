// Pedaços da ficha do cadastro usados pela tela do computador e pela do celular (CEL-04): selos, aviso de mesclagem, eventos e
// detalhes (endereços, contatos e observações).
import type { Schemas } from "@nitrous/api-client";
import { ClockCounterClockwise } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { rotuloAcaoCliente } from "../../lib/auditoria-rotulos";
import { compraSituacaoClass, compraSituacaoLabel, dataHoraBR, situacaoClass, situacaoLabel } from "../../lib/format";
import { numeroAte } from "../../lib/numeros";
import { api } from "../../lib/session";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { OCULTO, oculto, ValorProtegido, type Classe } from "../../ui/Protegido";
import { PAPEIS, type TipoPessoaRota } from "./comum";
import { SEGMENTO_CLASSE, type FichaPessoa } from "./PessoaFichaDados";
import "./mesclar.css";

export type CadastroDaFicha = Schemas["Pessoa"];

/** Valor sensível mascarado ou oculto, com «Mostrar» para quem pode (PERM-17). */
export const verProtegido = (rota: TipoPessoaRota, d: CadastroDaFicha) => (campo: string, classe: Classe, valor?: string | null, formatar?: (v: string) => string) => (
  <ValorProtegido alvo={{ recurso: PAPEIS[rota].papel, id: d.id, campo }} classe={classe} valor={valor} restricoes={d} formatar={formatar} vazio="" />
);

export function SelosDoCadastro({ rota, d, rfm, risco }: { rota: TipoPessoaRota; d: CadastroDaFicha; rfm: FichaPessoa["rfm"]["data"]; risco: FichaPessoa["risco"]["data"] }) {
  return (
    <>
      {rota === "clientes" && d.situacao ? <span className={`status ${situacaoClass[d.situacao]}`}>{situacaoLabel[d.situacao]}</span> : null}
      {rota === "fornecedores" && d.compra_situacao && d.compra_situacao !== "liberado" ? (
        <span className={`status ${compraSituacaoClass[d.compra_situacao]}`} title={d.compra_motivo || undefined} data-testid="ficha-compra-situacao">
          {compraSituacaoLabel[d.compra_situacao]} para compras
        </span>
      ) : null}
      {rfm?.segmento && <Link to="/relatorios/$grupo/$id" params={{ grupo: "vendas", id: "clientes-rfm" }} className={`status ${SEGMENTO_CLASSE[rfm.segmento] ?? "s-draft"}`} style={{ whiteSpace: "normal", maxWidth: "100%" }} title={`RFM ${rfm.r}${rfm.f}${rfm.m}: ${rfm.compras} compras nos últimos 12 meses, ${rfm.dias} dias desde a última`} data-testid="selo-rfm">{rfm.segmento_nome}</Link>}
      {!d.ativo && <span className="status s-draft">Inativo</span>}
      {risco?.nivel && <Link to="/relatorios/$grupo/$id" params={{ grupo: "vendas", id: "carteira-em-risco" }} className={`status ${risco.nivel === "atencao" ? "s-vencer" : "s-atraso"}`} title={`${risco.dias} dias sem compras; ciclo típico de ${numeroAte(Number(risco.ciclo_dias), 3)} dias`} data-testid="selo-em-risco">Em risco · {risco.dias} dias sem compras</Link>}
      {rota === "clientes" && d.venda_situacao && d.venda_situacao !== "liberado" && (
        <span className={`status ${d.venda_situacao === "bloqueado" ? "s-cancel" : "s-wait"}`} data-testid="ficha-venda-situacao">
          {d.venda_situacao === "bloqueado" ? "Bloqueado para venda" : "Em espera"}
        </span>
      )}
    </>
  );
}

export function AvisoMesclado({ rota, d }: { rota: TipoPessoaRota; d: CadastroDaFicha }) {
  const cfg = PAPEIS[rota];
  if (!d.mesclado_em) return null;
  return (
    <div className="mescla-ficha reveal" role="status" data-testid="mesclado-em">
      <span>
        Mesclad{cfg.artigo} em {dataHoraBR(d.mesclado_em.em)} no cadastro
      </span>
      <Link to={`/cadastros/${rota}/${d.mesclado_em.destino_id}`} className="link">
        {d.mesclado_em.destino_nome} #{d.mesclado_em.destino_codigo}
      </Link>
      <span className="muted">{d.mesclado_em.por ? `por ${d.mesclado_em.por}` : ""}</span>
    </div>
  );
}

export function EventosDoCadastro({ rota, id }: { rota: TipoPessoaRota; id: string }) {
  const eventos = useQuery({ queryKey: [rota, "eventos", id], queryFn: () => api.call(api.client.GET(`/${rota}/{id}/eventos` as "/clientes/{id}/eventos", { params: { path: { id } } })) });
  return (
    <CorpoDaLista q={eventos} oque="os eventos">
      <ul className="timeline big">
        {(eventos.data ?? []).map((e) => (
          <li key={e.id} className="done">
            <span />
            <div title={rotuloAcaoCliente(e.acao).codigo}>
              {rotuloAcaoCliente(e.acao).texto}
              {e.acao === "atualizado" && !!e.dados && (
                <small className="mudancas">{Object.keys((e.dados as { campos?: Record<string, unknown> }).campos ?? {}).join(", ") || "sem alterações"}</small>
              )}
              <small>
                <ClockCounterClockwise className="ic sm" /> {dataHoraBR(e.criado_em)} · {e.ator_nome || "Sistema"}
                {e.canal === "mcp" ? " · via agente de IA (MCP)" : ""}
              </small>
            </div>
          </li>
        ))}
      </ul>
    </CorpoDaLista>
  );
}

export function DetalhesDoCadastro({ rota, d }: { rota: TipoPessoaRota; d: CadastroDaFicha }) {
  const ver = verProtegido(rota, d);
  return (
    <div className="detalhes">
      <section>
        <h3>Endereços</h3>
        {(d.enderecos ?? []).length === 0 && <p className="muted small">Nenhum endereço.</p>}
        {(d.enderecos ?? []).map((e, i) => (
          <p key={i}>
            <b>{e.tipo_nome || "Endereço"}</b>
            {e.principal && <span className="badge-soon">principal</span>}
            <br />
            {oculto(d, "contato") ? <span className="muted">{OCULTO}</span> : ver(`enderecos.${i}.logradouro`, "contato", e.logradouro)}
            {e.numero ? <>, {ver(`enderecos.${i}.numero`, "contato", e.numero)}</> : ""} {ver(`enderecos.${i}.complemento`, "contato", e.complemento)} · {e.bairro} · {e.cidade}/{e.uf} · CEP {ver(`enderecos.${i}.cep`, "contato", e.cep)}
          </p>
        ))}
      </section>
      <section>
        <h3>Contatos</h3>
        {(d.contatos ?? []).length === 0 && <p className="muted small">Nenhum contato extra.</p>}
        {(d.contatos ?? []).map((c, i) => (
          <p key={i}>
            <b>{c.tipo_nome || "Contato"}</b> {c.nome && `· ${c.nome}`} — {ver(`contatos.${i}.valor`, "contato", c.valor)}
          </p>
        ))}
      </section>
      {d.observacoes && (
        <section>
          <h3>Observações</h3>
          <p style={{ whiteSpace: "pre-wrap" }}>{d.observacoes}</p>
        </section>
      )}
    </div>
  );
}
