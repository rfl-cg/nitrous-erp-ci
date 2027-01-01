import type { Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, Copy, EnvelopeSimple } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { useSaidaDaFolha } from "./folha";
import { msgErroSimples } from "../../lib/erro";
import { contagem, dataHoraBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { Modal, useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { useCopiar } from "../../ui/useCopiar";
import { Selo } from "./comum";

type Config = Schemas["EntradaXMLConfig"];
type Mensagem = Schemas["EntradaXMLMensagem"];

const ESTADO: Record<string, { nome: string; cor: string }> = {
  importada: { nome: "Importada", cor: "verde" },
  parcial: { nome: "Em parte", cor: "amarelo" },
  erro: { nome: "Com erro", cor: "vermelho" },
  aguardando_confirmacao: { nome: "Aguarda confirmação", cor: "azul" },
  descartada: { nome: "Descartada", cor: "cinza" },
};

/** Receber XML de compras por e-mail (CON-10): endereço da empresa, remetentes confiáveis, guia de encaminhamento e histórico. */
export function EntradaXMLModal({ open, onClose, onImportado }: { open: boolean; onClose: () => void; onImportado: () => void }) {
  const can = useCan();
  const podeEditar = can("fiscal.compras.importar");
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const [copiar] = useCopiar();
  const [lista, setLista] = useEstadoDaTela("entrada-xml:remetentes", "");
  const cfg = useQuery({ queryKey: ["fiscal-entrada-xml"], enabled: open, queryFn: () => api.call(api.client.GET("/fiscal/entrada-xml")) });
  const hist = useQuery({
    queryKey: ["fiscal-entrada-xml-mensagens"],
    enabled: open,
    staleTime: 0, // o e-mail chega por fora da tela: reabrir a janela busca de novo
    queryFn: () => api.call(api.client.GET("/fiscal/entrada-xml/mensagens", { params: { query: { per_page: 10 } } })),
  });
  const endereco = cfg.data?.endereco ?? null;
  const doServidor = (endereco?.remetentes_confiaveis ?? []).join("\n");
  // só quando o servidor muda: a troca de vista não passa por cima do que se digitou
  useReiniciarNaTela("entrada-xml:remetentes", `${endereco?.id}:${doServidor}`, () => setLista(doServidor));

  const erro = (e: unknown, padrao: string) => toast(msgErroSimples(e, padrao), "erro");
  const atualizar = (c: Config) => qc.setQueryData(["fiscal-entrada-xml"], c);
  const geracao = useAcaoUnica(async () => {
    if (endereco && !(await confirm("Gerar um novo endereço?", "O endereço atual é desativado imediatamente. Atualize a regra de encaminhamento no Gmail ou no Outlook com o novo endereço.", "Gerar novo endereço", true))) return;
    try {
      atualizar(await api.call(api.client.POST("/fiscal/entrada-xml/endereco")));
      toast(endereco ? "Novo endereço gerado." : "Endereço gerado.");
    } catch (e) {
      erro(e, "Não foi possível gerar o endereço.");
    }
  });
  const gravacao = useAcaoUnica(async () => {
    try {
      atualizar(await api.call(api.client.PUT("/fiscal/entrada-xml/remetentes", { body: { remetentes: lista.split(/[\n,;]+/).map((x) => x.trim()).filter(Boolean) } })));
      toast("Remetentes salvos.");
    } catch (e) {
      erro(e, "Não foi possível salvar os remetentes.");
    }
  });
  const decisao = useAcaoUnica(async (m: Mensagem, acao: "confirmar" | "descartar") => {
    try {
      const params = { params: { path: { id: m.id } } };
      if (acao === "confirmar") {
        const r = await api.call(api.client.POST("/fiscal/entrada-xml/mensagens/{id}/confirmar", params));
        toast(`${contagem(r.importadas, "importada", "importadas")}${r.erros ? ` · ${r.erros} com erro` : ""}`, r.erros ? "erro" : undefined);
        onImportado();
      } else {
        await api.call(api.client.POST("/fiscal/entrada-xml/mensagens/{id}/descartar", params));
        toast("E-mail descartado.");
      }
      qc.invalidateQueries({ queryKey: ["fiscal-entrada-xml-mensagens"] });
    } catch (e) {
      erro(e, "Não foi possível concluir.");
    }
  });
  const ocupado = geracao.ocupado || gravacao.ocupado || decisao.ocupado;

  // fechar descarta a lista digitada e não salva
  const saida = useSaidaDaFolha(!!endereco && lista !== doServidor, () => (setLista(doServidor), onClose()));
  return (
    <>
    <Modal
      open={open}
      onClose={saida.fechar}
      title="Receber XML por e-mail"
      wide
      footer={
        <button className="btn primary" onClick={saida.fechar} data-testid="fechar-entrada-xml">
          Fechar
        </button>
      }
    >
      <p className="muted" style={{ marginTop: 0 }}>
        Solicite ao fornecedor o envio dos XMLs a este endereço, ou crie uma regra no seu e-mail que encaminhe as notas recebidas. Os XMLs (e .zip) são incluídos em Notas de compras e o resultado é avisado no sino.
      </p>
      <CorpoDaLista q={cfg} oque="o endereço de entrada">
        {!endereco ? (
          <div className="ex-vazio">
            <EnvelopeSimple className="ic" />
            <p>A empresa ainda não tem um endereço de entrada.</p>
            {podeEditar ? (
              <button className="btn primary" disabled={ocupado} aria-busy={geracao.ocupado} onClick={() => void geracao.executar()} data-testid="gerar-entrada-xml">
                Gerar endereço
              </button>
            ) : (
              <small>Solicite ao administrador da empresa a geração do endereço.</small>
            )}
          </div>
        ) : (
          <>
            <div className="ex-endereco" data-testid="entrada-xml-endereco">
              <code>{endereco.endereco}</code>
              <button className="btn" onClick={() => void copiar(endereco.endereco, { ok: "Endereço copiado." })} aria-label="Copiar endereço" data-testid="copiar-entrada-xml">
                <Copy className="ic" />
                Copiar
              </button>
              {podeEditar && (
                <button className="btn" disabled={ocupado} aria-busy={geracao.ocupado} onClick={() => void geracao.executar()} aria-label="Gerar novo endereço" data-testid="girar-entrada-xml">
                  <ArrowsClockwise className="ic" />
                  Gerar novo
                </button>
              )}
            </div>
            <div className="ex-bloco">
              <b>Remetentes confiáveis</b>
              <small className="muted">Um e-mail ou @domínio por linha. Vazio: todo e-mail aguarda a sua conferência. Preenchido: apenas remetentes da lista importam diretamente (NF-e autorizada, sem falha de DMARC); os demais aguardam a sua confirmação. Considera-se o endereço que entrega o e-mail: no encaminhamento automático, o seu provedor pode alterá-lo.</small>
              <textarea rows={3} value={lista} onChange={(e) => setLista(e.target.value)} disabled={!podeEditar} aria-label="Remetentes confiáveis" data-testid="remetentes-entrada-xml" style={{ width: "100%" }} />
              {podeEditar && (
                <div>
                  <button className="btn" disabled={ocupado} aria-busy={gravacao.ocupado} onClick={() => void gravacao.executar()} data-testid="salvar-remetentes-entrada-xml">
                    Salvar remetentes
                  </button>
                </div>
              )}
            </div>
          </>
        )}
      </CorpoDaLista>

      <div className="ex-bloco">
        <b>Instruções de encaminhamento</b>
        <details>
          <summary>Gmail</summary>
          <ol>
            <li>Configurações › Ver todas as configurações › Encaminhamento e POP/IMAP › Adicionar um endereço de encaminhamento, e informe o endereço acima.</li>
            <li>O Google envia um código de confirmação para o endereço; o código consta no assunto, exibido no histórico abaixo. Digite-o no Gmail.</li>
            <li>Em Filtros e endereços bloqueados › Criar um novo filtro: use «Tem anexo» e o remetente do fornecedor (ou «has:attachment filename:xml»), e marque «Encaminhar para».</li>
          </ol>
        </details>
        <details>
          <summary>Outlook</summary>
          <ol>
            <li>Configurações › E-mail › Regras › Adicionar nova regra.</li>
            <li>Condição: «Tem anexo» e, opcionalmente, «De» o fornecedor. Ação: «Encaminhar para», com o endereço acima.</li>
            <li>Marque «Parar de processar mais regras» para impedir que outra regra altere esses e-mails.</li>
          </ol>
        </details>
      </div>

      <div className="ex-bloco">
        <b>Últimos e-mails recebidos</b>
        <CorpoDaLista q={hist} oque="os e-mails recebidos" vazio={(hist.data?.items ?? []).length === 0 ? <small className="muted">Nenhum e-mail recebido ainda.</small> : null}>
          <ul className="ex-hist" data-testid="entrada-xml-historico">
            {hist.data?.items.map((m) => (
              <li key={m.id}>
                <div className="ex-hist-topo">
                  <Selo s={ESTADO[m.estado] ?? ESTADO.erro} />
                  <span>{m.remetente_mascarado}</span>
                  <small className="muted">{dataHoraBR(m.recebida_em)}</small>
                </div>
                {m.assunto && <small className="ex-hist-assunto">{m.assunto}</small>}
                <small className="muted">
                  {contagem(m.importadas, "importada", "importadas")} · {contagem(m.duplicadas, "repetida", "repetidas")} · {m.erros + m.nao_suportados} com problema
                </small>
                {m.estado !== "importada" &&
                  m.detalhes
                    .filter((d) => d.status === "erro" || d.status === "nao_suportado")
                    .slice(0, 3)
                    .map((d, i) => (
                      <small key={i} className="err">
                        {d.arquivo}: {d.mensagem}
                      </small>
                    ))}
                {m.estado === "aguardando_confirmacao" && podeEditar && (
                  <div className="ex-hist-acoes">
                    <button className="btn primary" disabled={ocupado} onClick={() => void decisao.executar(m, "confirmar")} data-testid="confirmar-entrada-xml">
                      Importar
                    </button>
                    <button className="btn" disabled={ocupado} onClick={() => void decisao.executar(m, "descartar")} data-testid="descartar-entrada-xml">
                      Descartar
                    </button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        </CorpoDaLista>
      </div>
      {node}
      {saida.marca}
    </Modal>
    {saida.node}
    </>
  );
}
