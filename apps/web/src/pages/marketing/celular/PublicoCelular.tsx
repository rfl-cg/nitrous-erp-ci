// Editor e contagem de público no celular (CEL-16B), reutilizado na tela principal e na etapa 1 da campanha.
import { Plus, Trash, Users } from "@phosphor-icons/react";
import { SemConexao } from "../../../ui/celular/Estados";
import { Linha } from "../../../ui/celular/Linha";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { BotoesPagina } from "../../../ui/Paginacao";
import { Button, Field, Input, Select } from "../../../ui/ui";
import { CondicaoEditor } from "../Promocoes";
import {
  bloqueadosEDuplicados,
  opcoesSelect,
  TIPOS_CONDICAO,
  usePublicoEditor,
  type CriteriosPublico,
} from "../publico-regras";
import "./marketing-celular.css";

export function PublicoCelular({
  chave = "mk-publico-lista",
  inicial,
  atualizar,
}: {
  chave?: string;
  inicial?: CriteriosPublico;
  atualizar?: (p: CriteriosPublico) => void;
}) {
  const p = usePublicoEditor({ chave, inicial, atualizar });

  return (
    <div className="mk-cel-form">
      <section className="cel-cartao mk-cel-cartao">
        <h2>Público</h2>
        <p className="mk-cel-texto">Todos os clientes com consentimento, aplicadas as condições abaixo.</p>

        <Field label="Buscar público salvo">
          <Input value={p.busca} onChange={(e) => p.setBusca(e.target.value)} />
        </Field>
        <Field label="Carregar público salvo">
          <Select value="" placeholder="Selecione" options={opcoesSelect(p.lista.data?.items)} onChange={(e) => p.carregarSalvo(e.target.value)} />
        </Field>

        {p.semRedeLista ? (
          <SemConexao detalhe="Conecte-se à internet para consultar os públicos salvos." />
        ) : (
          <>
            {estadoDaLista(p.lista, false) === "erro" && <ErroCarregar q={p.lista} oque="os públicos salvos" />}
            <AvisoAtualizar q={p.lista} />
          </>
        )}

        <Field label="Combinação">
          <Select
            value={p.combinar}
            onChange={(e) => p.setCombinar(e.target.value === "ou" ? "ou" : "e")}
            options={[
              { value: "e", label: "Todas as condições (E)" },
              { value: "ou", label: "Qualquer uma (OU)" },
            ]}
          />
        </Field>

        {p.condicoes.map(({ chave: idChave, valor }) => (
          <fieldset className="mk-cel-subcartao" key={idChave}>
            <div className="mk-cel-subcartao-topo">
              <strong>{TIPOS_CONDICAO.find((t) => t.value === valor.tipo)?.label ?? "Condição"}</strong>
              <Button type="button" className="btn ghost" onClick={() => p.remover(idChave)}>
                <Trash className="ic" aria-hidden="true" />
                Remover condição
              </Button>
            </div>
            <CondicaoEditor valor={valor} mudar={(novo) => p.alterar(idChave, novo)} classe="mk-cel-form" />
          </fieldset>
        ))}

        <Field label="Tipo de condição">
          <Select
            value={p.tipo}
            placeholder="Selecione"
            options={TIPOS_CONDICAO}
            onChange={(e) => p.setTipo(e.target.value as typeof p.tipo)}
          />
        </Field>
        <Button type="button" className="cel-bt" onClick={p.adicionar} disabled={!p.tipo || p.condicoes.length >= 20}>
          <Plus className="ic" aria-hidden="true" />
          Adicionar condição
        </Button>

        {p.pode("marketing.promocoes.editar") && (
          <form
            className="mk-cel-form"
            onSubmit={(e) => {
              e.preventDefault();
              void p.salvar();
            }}
          >
            <Field label="Nome do público">
              <Input value={p.nome} maxLength={100} onChange={(e) => p.setNome(e.target.value)} />
            </Field>
            <Button type="submit" className="cel-bt primary" disabled={!p.nome.trim() || !p.pronto || p.salvando} carregando={p.salvando}>
              Salvar como público
            </Button>
          </form>
        )}
      </section>

      <section className="cel-cartao mk-cel-cartao" aria-busy={p.pronto && !p.dados && !p.contagem.isError && !p.semRedeContagem}>
        <h2>Destinatários</h2>
        {!p.pronto ? (
          <p className="mk-cel-texto">Complete as condições para calcular o público.</p>
        ) : p.semRedeContagem ? (
          <>
            <SemConexao detalhe="Conecte-se à internet para calcular os destinatários." />
            <Button type="button" className="cel-bt" onClick={() => void p.contagem.refetch()}>
              Tentar novamente
            </Button>
          </>
        ) : estadoDaLista(p.contagem, false) === "erro" ? (
          <ErroCarregar q={p.contagem} oque="o público" />
        ) : !p.dados ? (
          <p className="mk-cel-texto">Calculando público…</p>
        ) : (
          <>
            <dl className="mk-cel-dl" aria-live="polite">
              <div>
                <dt>Clientes que atendem às condições</dt>
                <dd>{p.dados.atendem}</dd>
              </div>
              <div>
                <dt>Com e-mail válido</dt>
                <dd>{p.dados.com_email}</dd>
              </div>
              <div>
                <dt>Com consentimento ativo</dt>
                <dd>{p.dados.com_consentimento}</dd>
              </div>
              <div>
                <dt>Fora da lista de bloqueio</dt>
                <dd>{p.dados.fora_do_bloqueio}</dd>
              </div>
            </dl>
            {(p.dados.bloqueados > 0 || p.dados.duplicados > 0) && (
              <p className="mk-cel-aviso">
                {bloqueadosEDuplicados(p.dados)}
              </p>
            )}
            {p.dados.fora_do_bloqueio > 0 && (
              <Button type="button" className="cel-bt" aria-expanded={p.amostra} onClick={p.alternarAmostra}>
                <Users className="ic" aria-hidden="true" />
                {p.amostra ? "Ocultar destinatários" : `Ver os ${p.dados.fora_do_bloqueio} destinatários`}
              </Button>
            )}
            {p.amostra && (
              <>
                <ul className="cel-cartao cel-lista" aria-label="Destinatários da amostra">
                  {p.dados.amostra.items?.map((c) => (
                    <Linha key={c.id} titulo={c.nome} secundaria={c.email} />
                  ))}
                </ul>
                {p.dados.amostra.total > p.dados.amostra.per_page && (
                  <div className="mk-cel-paginacao">
                    <BotoesPagina pagina={p.pagina} total={p.dados.amostra.total} tamanho={p.dados.amostra.per_page} paginar={p.setPagina} />
                  </div>
                )}
              </>
            )}
          </>
        )}
      </section>
    </div>
  );
}
