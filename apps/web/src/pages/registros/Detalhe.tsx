// REG-05: o conteúdo de um registro aberto, comum à gaveta (computador e tablet) e à tela inteira (celular).
import { Copy } from "@phosphor-icons/react";
import { fmtDataHoraSeg } from "../../lib/datas";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { useCopiar } from "../../ui/useCopiar";
import { Spinner } from "../../ui/ui";
import { nomeGravidade, quemFez, SITUACAO, type useDetalhe } from "./dados";

const vazio = (v: string | null | undefined) => v ?? "Não informado";

export function ConteudoDoRegistro({ aberto, podeDetalhe }: { aberto: ReturnType<typeof useDetalhe>; podeDetalhe: boolean }) {
  const [copiar] = useCopiar();
  const { registro: r, detalhe: d, consulta, falhou, valido } = aberto;
  if (!r) {
    if (podeDetalhe && valido) return falhou ? <ErroCarregar q={consulta} oque="o registro" /> : <Spinner />;
    return <p className="reg-nota" role="status">Registro não encontrado nesta página. Feche e selecione um registro da lista.</p>;
  }
  return (
    <div className="reg-detalhe" data-testid="registro-detalhe">
      <dl className="reg-dados">
        <div><dt>Data e hora</dt><dd>{fmtDataHoraSeg(r.quando)}</dd></div>
        <div><dt>O que aconteceu</dt><dd>{r.rotulo}</dd></div>
        <div><dt>Área</dt><dd>{r.area_nome}</dd></div>
        <div><dt>Pessoa ou agente</dt><dd>{quemFez(r)}</dd></div>
        <div><dt>Resultado</dt><dd>{nomeGravidade(r.gravidade)}</dd></div>
        {SITUACAO[r.resultado] && <div><dt>Situação</dt><dd>{SITUACAO[r.resultado]}</dd></div>}
      </dl>
      {r.operacao && (
        <div className="reg-operacao">
          <span>
            <span className="reg-rotulo">Código da operação</span>
            <code data-testid="registro-operacao">{r.operacao}</code>
          </span>
          <button type="button" className="btn reg-alvo" onClick={() => void copiar(r.operacao!, { ok: "Código da operação copiado." })}>
            <Copy className="ic" aria-hidden="true" />
            Copiar código
          </button>
        </div>
      )}
      {r.fonte !== "alteracoes" ? (
        <p className="reg-nota">Acessos e integrações não têm valores de antes e depois.</p>
      ) : !podeDetalhe ? (
        <p className="reg-nota">Os valores de antes e depois exigem a permissão «Consultar a central de registros da empresa».</p>
      ) : falhou ? (
        <ErroCarregar q={consulta} oque="os valores de antes e depois" compacto />
      ) : !d ? (
        <Spinner />
      ) : d.detalhe !== "disponivel" ? (
        <p className="reg-nota" role="status">Detalhe não disponível para este registro.</p>
      ) : (
        <section aria-labelledby="reg-alteracoes">
          <h3 id="reg-alteracoes">Valores alterados</h3>
          {d.campos?.length ? (
            <ul className="reg-campos">
              {d.campos.map((c, i) => (
                <li key={i} data-testid="registro-campo">
                  <b>{c.campo}</b>
                  <dl>
                    <div><dt>Valor anterior</dt><dd>{vazio(c.antes)}</dd></div>
                    <div><dt>Novo valor</dt><dd>{vazio(c.depois)}</dd></div>
                  </dl>
                </li>
              ))}
            </ul>
          ) : null}
          {d.campos_sem_valor?.length ? <p className="reg-nota">Campos alterados sem valor para exibição: {d.campos_sem_valor.join(", ")}.</p> : null}
          {d.outros_campos > 0 && <p className="reg-nota">{d.outros_campos === 1 ? "Há mais 1 campo alterado, sem nome para exibição." : `Há mais ${d.outros_campos} campos alterados, sem nome para exibição.`}</p>}
          {!d.campos?.length && !d.campos_sem_valor?.length && !d.outros_campos && <p className="reg-nota">Não há valores alterados para exibir neste registro.</p>}
        </section>
      )}
    </div>
  );
}
