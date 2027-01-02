import { useEffect, useRef, useState } from "react";
import { arred, decimalApi, parseNum } from "@nitrous/numeros";
import { ApiError, get, post, put } from "../api";
import { brl, paraCampo } from "../format";
import { Estado, useCarga, useToast } from "../ui";
import { Campo, desatualizado, ErroDeCampo, Marca, ModalForm, Texto, type Erros } from "./planos-form";
import type { Catalogo, EmpresaAfetada, Plano, Previa, Servico, Servicos } from "./planos.tipos";

// SAAS-01B: janelas de planos e serviços. Toda gravação pede o motivo; o que mexe em empresas mostra a prévia antes.

type Janela = { fechar: () => void; feito: (moveu?: boolean) => void; recarregar: () => void };

const USE_APLICAR = "Para levar as condições atuais aos contratos, use «Aplicar condições atuais».";

/** Valor em reais do servidor para leitura; ausente ou zero é «sem preço», como o servidor trata. */
export const emReais = (v?: string) => (v && Number(v) ? brl(Number(v)) : null);
const dePara = (rotulo: string, antes?: string, depois?: string) => {
  const [de, para] = [emReais(antes), emReais(depois)];
  if (de === para) return "";
  const reducao = de && para && Number(depois) < Number(antes) ? "Redução " : "";
  return `${rotulo}: ${reducao}de ${de ?? "sem preço"} para ${para ?? "sem preço"}`;
};

/** A prévia deixou de valer, ou o servidor pediu a confirmação: é preciso lê-la outra vez e confirmar sobre ela. */
const previaVencida = (e: unknown) => e instanceof ApiError && !desatualizado(e) && (e.status === 409 || !!e.fields.aceitar_reducao);

const CODIGO = /^[a-z][a-z0-9_]{1,31}$/;
const DICA_CODIGO = "Letras minúsculas, números e «_». Não pode ser alterado depois.";
const GB = 2 ** 30;

const dinheiro = (v?: string) => (v ? paraCampo(v) : "");
const LIMITE: Record<string, string> = {
  usuarios: "usuários", lojas: "lojas", notas_mes: "notas fiscais por mês", mensagens_mes: "mensagens por mês", ia_brl_mes: "uso de IA por mês", armazenamento_bytes: "armazenamento",
};

function inteiro(erros: Erros, nome: string, v: string): number | undefined {
  const t = v.trim();
  if (!t) return undefined;
  if (!/^\d{1,8}$/.test(t) || Number(t) < 1) erros[nome] = "Informe um número inteiro a partir de 1, ou deixe em branco.";
  return Number(t);
}

function nomeECodigo(erros: Erros, nome: string, codigo: string | null, emUso: { codigo: string }[]) {
  if (nome.trim().length < 2) erros.nome = "Informe o nome, com pelo menos 2 caracteres.";
  if (codigo === null) return;
  if (!CODIGO.test(codigo)) erros.codigo = "Use de 2 a 32 letras minúsculas, números ou «_», começando por letra.";
  else if (emUso.some((x) => x.codigo === codigo)) erros.codigo = "Este código já está em uso.";
}

const recusar = (erros: Erros) => {
  if (Object.keys(erros).length) throw new ErroDeCampo(erros);
};

/** Empresas que a gravação alcança e o que muda para cada uma. */
function Afetadas({ empresas, mantem }: { empresas: EmpresaAfetada[]; mantem?: boolean }) {
  const servicos = useCarga(() => get<Servicos>("/plataforma/servicos"), []);
  const nome = (c: string) => servicos.dados?.itens.find((s) => s.codigo === c)?.nome ?? c;
  const efeito = (e: EmpresaAfetada) => {
    if (mantem) return "Mantém as condições atuais";
    const partes = [
      e.perde_limites.length ? `Limite menor: ${e.perde_limites.map((l) => LIMITE[l] ?? l).join(", ")}` : "",
      e.perde_servicos.length ? `Deixa de ter: ${e.perde_servicos.map(nome).join(", ")}` : "",
      dePara("Mensalidade", e.preco_mensal_antes, e.preco_mensal_depois),
      dePara("Anuidade", e.preco_anual_antes, e.preco_anual_depois),
    ].filter(Boolean);
    return partes.join(" · ") || "Sem redução";
  };
  return (
    <ul className="pl-afetadas">
      {empresas.map((e) => (
        <li key={e.id}>
          <b>{e.nome}</b>
          <span>{efeito(e)}{e.congelada && !mantem ? " · tinha condições anteriores" : ""}{e.isenta ? " · sem limites" : ""}</span>
        </li>
      ))}
    </ul>
  );
}

function Confirmacao({ erros, marcado, mudar }: { erros: Erros; marcado: boolean; mudar: (v: boolean) => void }) {
  return (
    <div className="pl-cheio">
      <Marca name="aceitar_reducao" aria-invalid={erros.aceitar_reducao ? true : undefined} marcado={marcado} mudar={mudar}>
        Confirmo a redução de limites ou serviços e a alteração de preço
      </Marca>
      {erros.aceitar_reducao ? <span className="form-err">{erros.aceitar_reducao}</span> : null}
    </div>
  );
}

export function EditarPlano({ plano, planos, servicos, fechar, feito, recarregar }: Janela & { plano: Plano | null; planos: Plano[]; servicos: Servico[] }) {
  const toast = useToast();
  const gbInicial = plano?.max_armazenamento_bytes ? paraCampo(arred(plano.max_armazenamento_bytes / GB)) : "";
  const [f, setF] = useState(() => ({
    codigo: "", nome: plano?.nome ?? "", descricao: plano?.descricao ?? "", mensal: dinheiro(plano?.preco_mensal), anual: dinheiro(plano?.preco_anual),
    usuarios: plano?.max_usuarios?.toString() ?? "", lojas: plano?.max_lojas?.toString() ?? "", notas: plano?.max_notas_mes?.toString() ?? "",
    mensagens: plano?.max_mensagens_mes?.toString() ?? "", ia: dinheiro(plano?.max_ia_brl_mes), gb: gbInicial,
    destaque: plano?.destaque ?? false, visivel: plano?.visivel_cadastro ?? true, todos: plano?.todos_servicos ?? false, modulos: plano?.modulos ?? [],
  }));
  const [aplicar, setAplicar] = useState<"novos" | "todos">("novos");
  // a prévia vale para as condições que a geraram: qualquer alteração depois dela pede outra
  const [vista, setVista] = useState<{ chave: string; previa: Previa } | null>(null);
  const [aceito, setAceito] = useState(false);
  const mudar = <K extends keyof typeof f>(k: K, v: (typeof f)[K]) => setF((a) => ({ ...a, [k]: v }));
  const condicoes = [f.mensal, f.anual, f.usuarios, f.lojas, f.notas, f.mensagens, f.ia, f.gb, f.todos, [...f.modulos].sort()];
  const chave = JSON.stringify([condicoes, aplicar]);
  const [inicial] = useState(() => JSON.stringify(condicoes));
  const alterou = JSON.stringify(condicoes) !== inicial;
  const previa = vista?.chave === chave ? vista.previa : null;
  const precisaConfirmar = !!previa && aplicar === "todos" && previa.exige_confirmacao;
  // a prévia entra no fim da janela: leva o foco até ela uma vez
  const quadro = useRef<HTMLElement>(null);
  useEffect(() => {
    if (!previa) return;
    quadro.current?.focus();
  }, [previa]);

  async function enviar(motivo: string) {
    const erros: Erros = {};
    nomeECodigo(erros, f.nome, plano ? null : f.codigo, planos);
    const usuarios = inteiro(erros, "max_usuarios", f.usuarios);
    const lojas = inteiro(erros, "max_lojas", f.lojas);
    const notas = inteiro(erros, "max_notas_mes", f.notas);
    const mensagens = inteiro(erros, "max_mensagens_mes", f.mensagens);
    let bytes = plano?.max_armazenamento_bytes;
    if (f.gb !== gbInicial) {
      const n = parseNum(f.gb);
      if (f.gb.trim() && !(n > 0)) erros.max_armazenamento_bytes = "Informe um número maior que zero, ou deixe em branco.";
      bytes = f.gb.trim() ? Math.round(n * GB) : undefined;
    }
    if ((plano?.ativo ?? true) && !f.todos && f.modulos.length === 0) erros.modulos = "Selecione «Todos os serviços» ou pelo menos um serviço.";
    recusar(erros);
    // preço em branco: retira o que havia; onde não havia preço, nem vai no corpo
    const preco = (v: string, havia?: string) => (v.trim() || havia ? decimalApi(v) : undefined);
    const base = {
      max_usuarios: usuarios, max_lojas: lojas, modulos: f.todos ? [] : f.modulos,
      comercial: {
        preco_mensal: preco(f.mensal, plano?.preco_mensal), preco_anual: preco(f.anual, plano?.preco_anual), max_notas_mes: notas, max_mensagens_mes: mensagens,
        max_ia_brl_mes: f.ia.trim() ? decimalApi(f.ia) : undefined, max_armazenamento_bytes: bytes, destaque: f.destaque, visivel_cadastro: f.visivel, todos_servicos: f.todos,
      },
    };
    const codigo = plano?.codigo ?? f.codigo;
    // «Todos os contratos» sem alterar as condições não leva nada aos contratos: quem faz isso é «Aplicar condições atuais»
    const semEfeito = plano && aplicar === "todos" && !alterou;
    const nadaMudou = plano && f.nome.trim() === plano.nome && f.descricao.trim() === (plano.descricao ?? "")
      && f.destaque === plano.destaque && f.visivel === (plano.visivel_cadastro ?? true);
    if (semEfeito && nadaMudou) {
      toast(`Nenhuma alteração no plano. ${USE_APLICAR}`);
      feito();
      return;
    }
    if (plano && alterou && !previa) {
      const p = await post<Previa>(`/plataforma/planos/${codigo}/previa`, { acao: "salvar", atualizado_em: plano.atualizado_em, ...base });
      if (p.total > 0) {
        setVista({ chave, previa: p });
        setAceito(false);
        return;
      }
    }
    try {
      await put(`/plataforma/planos/${codigo}`, {
        nome: f.nome.trim(), descricao: f.descricao.trim(), ordem: plano?.ordem ?? 10, ativo: plano?.ativo ?? true, ...base,
        ...(plano ? { aplicar, atualizado_em: plano.atualizado_em, ...(previa ? { aceitar_reducao: precisaConfirmar && aceito, versao: previa.versao } : {}) } : { novo: true }), motivo,
      });
    } catch (e) {
      if (plano && previaVencida(e)) {
        setAceito(false);
        setVista({ chave, previa: await post<Previa>(`/plataforma/planos/${codigo}/previa`, { acao: "salvar", atualizado_em: plano.atualizado_em, ...base }) });
      }
      throw e;
    }
    toast(semEfeito ? `Plano salvo, sem alteração nas condições. ${USE_APLICAR}` : "Plano salvo");
    feito();
  }

  const conhecidos = servicos.filter((s) => s.ativo || f.modulos.includes(s.codigo));
  return (
    <ModalForm id="m-plano" larga titulo={plano ? `Editar ${plano.nome}` : "Novo plano"} botao={previa ? "Confirmar e salvar" : "Salvar"} fechar={fechar} enviar={enviar} aoDesatualizar={recarregar}>
      {(erros) => (
        <>
          {plano ? null : <Texto nome="codigo" rotulo="Código" dica={DICA_CODIGO} erros={erros} valor={f.codigo} mudar={(v) => mudar("codigo", v.toLowerCase())} maxLength={32} data-foco />}
          <Texto nome="nome" rotulo="Nome" erros={erros} valor={f.nome} mudar={(v) => mudar("nome", v)} maxLength={60} />
          <Texto nome="descricao" rotulo="Descrição" erros={erros} valor={f.descricao} mudar={(v) => mudar("descricao", v)} maxLength={300} inteiro />
          <Texto nome="preco_mensal" rotulo="Mensalidade em reais" dica="Em branco ou zero: preço não definido." erros={erros} valor={f.mensal} mudar={(v) => mudar("mensal", v)} inputMode="decimal" maxLength={20} />
          <Texto nome="preco_anual" rotulo="Anuidade em reais" erros={erros} valor={f.anual} mudar={(v) => mudar("anual", v)} inputMode="decimal" maxLength={20} />
          <Texto nome="max_usuarios" rotulo="Usuários" dica="Em branco: sem limite." erros={erros} valor={f.usuarios} mudar={(v) => mudar("usuarios", v)} inputMode="numeric" />
          <Texto nome="max_lojas" rotulo="Lojas" dica="Em branco: sem limite." erros={erros} valor={f.lojas} mudar={(v) => mudar("lojas", v)} inputMode="numeric" />
          <Texto nome="max_notas_mes" rotulo="Notas fiscais por mês" dica="Registrado no plano; ainda não é conferido." erros={erros} valor={f.notas} mudar={(v) => mudar("notas", v)} inputMode="numeric" />
          <Texto nome="max_mensagens_mes" rotulo="Mensagens por mês" dica="Registrado no plano; ainda não é conferido." erros={erros} valor={f.mensagens} mudar={(v) => mudar("mensagens", v)} inputMode="numeric" />
          <Texto nome="max_ia_brl_mes" rotulo="Uso de IA por mês em reais" dica="Registrado no plano; ainda não é conferido." erros={erros} valor={f.ia} mudar={(v) => mudar("ia", v)} inputMode="decimal" maxLength={20} />
          <Texto nome="max_armazenamento_bytes" rotulo="Armazenamento em GB" dica="Registrado no plano; ainda não é conferido." erros={erros} valor={f.gb} mudar={(v) => mudar("gb", v)} inputMode="decimal" />
          <fieldset className="pl-cheio pl-grupo">
            <legend>Serviços incluídos</legend>
            <p className="hint pl-cheio">Registrado no plano. O acesso aos serviços não incluídos ainda não é bloqueado.</p>
            <Marca name="modulos" aria-invalid={erros.modulos ? true : undefined} marcado={f.todos} mudar={(v) => mudar("todos", v)}>Todos os serviços</Marca>
            {conhecidos.map((s) => (
              <Marca key={s.codigo} disabled={f.todos} marcado={f.todos || f.modulos.includes(s.codigo)}
                mudar={(v) => mudar("modulos", v ? [...f.modulos, s.codigo] : f.modulos.filter((c) => c !== s.codigo))}>
                {s.nome}
              </Marca>
            ))}
            {erros.modulos ? <span className="form-err">{erros.modulos}</span> : null}
          </fieldset>
          <div className="pl-cheio pl-grupo">
            <Marca name="destaque" marcado={f.destaque} mudar={(v) => mudar("destaque", v)}>Plano em destaque</Marca>
            <Marca name="visivel_cadastro" marcado={f.visivel} mudar={(v) => mudar("visivel", v)}>Exibir no cadastro de empresas novas</Marca>
            <p className="hint pl-cheio">Destaque e exibição no cadastro passam a valer quando a seleção de plano no cadastro for ativada.</p>
          </div>
          {plano ? (
            <Campo nome="aplicar" rotulo="As novas condições valem para" erros={erros} inteiro>
              {(p) => (
                <select className="sel" value={aplicar} onChange={(e) => setAplicar(e.target.value as "novos" | "todos")} {...p}>
                  <option value="novos">Somente novos contratos</option>
                  <option value="todos">Todos os contratos</option>
                </select>
              )}
            </Campo>
          ) : null}
          {previa ? (
            <section className="pl-cheio pl-previa" aria-labelledby="pl-previa-t" tabIndex={-1} ref={quadro}>
              <h3 id="pl-previa-t">Empresas afetadas ({previa.total})</h3>
              <p>{aplicar === "novos" ? `${previa.total === 1 ? "A empresa deste plano mantém" : "As empresas deste plano mantêm"} o que contratou; as novas condições valem para as próximas contratações.` : "As novas condições passam a valer para todas as empresas do plano."}</p>
              {[dePara("Mensalidade", plano?.preco_mensal, decimalApi(f.mensal)), dePara("Anuidade", plano?.preco_anual, decimalApi(f.anual))].filter(Boolean).map((t) => <p key={t}>{t}</p>)}
              <Afetadas empresas={previa.empresas} mantem={aplicar === "novos"} />
              {precisaConfirmar ? <Confirmacao erros={erros} marcado={aceito} mudar={setAceito} /> : null}
            </section>
          ) : null}
        </>
      )}
    </ModalForm>
  );
}

export function DuplicarPlano({ plano, planos, fechar, feito }: Omit<Janela, "recarregar"> & { plano: Plano; planos: Plano[] }) {
  const toast = useToast();
  const [codigo, setCodigo] = useState("");
  const [nome, setNome] = useState("");
  return (
    <ModalForm id="m-duplicar" titulo={`Duplicar ${plano.nome}`} texto="O plano novo recebe os mesmos preços, limites e serviços, sem empresas." botao="Duplicar plano" fechar={fechar}
      enviar={async (motivo) => {
        const erros: Erros = {};
        nomeECodigo(erros, nome, codigo, planos);
        recusar(erros);
        await post(`/plataforma/planos/${plano.codigo}/duplicar`, { codigo, nome: nome.trim(), motivo });
        toast("Plano duplicado");
        feito();
      }}>
      {(erros) => (
        <>
          <Texto nome="codigo" rotulo="Código do plano novo" dica={DICA_CODIGO} erros={erros} valor={codigo} mudar={(v) => setCodigo(v.toLowerCase())} maxLength={32} data-foco />
          <Texto nome="nome" rotulo="Nome do plano novo" erros={erros} valor={nome} mudar={setNome} maxLength={60} />
        </>
      )}
    </ModalForm>
  );
}

export function ArquivarPlano({ plano, fechar, feito, recarregar }: Janela & { plano: Plano }) {
  const toast = useToast();
  const acao = plano.ativo ? "arquivar" : "reativar";
  return (
    <ModalForm id="m-arquivar" aoDesatualizar={recarregar} titulo={plano.ativo ? `Arquivar ${plano.nome}` : `Reativar ${plano.nome}`} botao={plano.ativo ? "Arquivar plano" : "Reativar plano"} fechar={fechar}
      texto={plano.ativo ? "O plano deixa de ser oferecido. As empresas que já o usam continuam nele." : "O plano volta a ser oferecido."}
      enviar={async (motivo) => {
        await post(`/plataforma/planos/${plano.codigo}/${acao}`, { motivo, atualizado_em: plano.atualizado_em });
        toast(plano.ativo ? "Plano arquivado" : "Plano reativado");
        feito();
      }} />
  );
}

export function ExcluirPlano({ plano, planos, fechar, feito, recarregar }: Janela & { plano: Plano; planos: Plano[] }) {
  const toast = useToast();
  const [destino, setDestino] = useState("");
  const [codigo, setCodigo] = useState("");
  const [aceito, setAceito] = useState(false);
  const temEmpresas = plano.empresas > 0;
  const previa = useCarga(() => (temEmpresas && destino ? post<Previa>(`/plataforma/planos/${plano.codigo}/previa`, { acao: "excluir", destino }) : Promise.resolve(null)), [destino]);
  const p = destino ? previa.dados : null;

  async function enviar(motivo: string) {
    const erros: Erros = {};
    if (temEmpresas && !destino) erros.destino = "Selecione o plano que vai receber as empresas.";
    if (!/^\d{6,10}$/.test(codigo.trim())) erros.codigo = "Informe o código do aplicativo autenticador.";
    recusar(erros);
    try {
      await post(`/plataforma/planos/${plano.codigo}/excluir`, {
        codigo: codigo.trim(), motivo, atualizado_em: plano.atualizado_em, ...(temEmpresas ? { destino, ...(p ? { aceitar_reducao: p.exige_confirmacao && aceito, versao: p.versao } : {}) } : {}),
      });
    } catch (e) {
      if (previaVencida(e)) {
        setAceito(false);
        previa.recarregar();
      }
      throw e;
    }
    toast("Plano excluído");
    feito();
  }

  return (
    <ModalForm id="m-excluir" aoDesatualizar={recarregar} perigo titulo={`Excluir ${plano.nome}`} botao={temEmpresas ? "Transferir e excluir" : "Excluir plano"} fechar={fechar} enviar={enviar}
      pronto={!temEmpresas || !destino || (!!previa.dados && !previa.carregando)}
      texto={temEmpresas ? `${plano.empresas === 1 ? "1 empresa neste plano precisa ser transferida" : `${plano.empresas} empresas neste plano precisam ser transferidas`} antes da exclusão. A exclusão não pode ser desfeita.` : "Nenhuma empresa usa este plano. A exclusão não pode ser desfeita."}>
      {(erros) => (
        <>
          {temEmpresas ? (
            <Campo nome="destino" rotulo="Transferir as empresas para" erros={erros} inteiro>
              {(a) => (
                <select className="sel" value={destino} onChange={(e) => { setDestino(e.target.value); setAceito(false); }} data-foco {...a}>
                  <option value="">Selecione o plano</option>
                  {planos.filter((x) => x.ativo && x.codigo !== plano.codigo).map((x) => <option key={x.codigo} value={x.codigo}>{x.nome}</option>)}
                </select>
              )}
            </Campo>
          ) : null}
          {temEmpresas && destino ? (
            <div className="pl-cheio pl-previa">
              <Estado c={previa} linhas={2}>{(v) => (v ? (
                <>
                  <Afetadas empresas={v.empresas} />
                  {v.exige_confirmacao ? <Confirmacao erros={erros} marcado={aceito} mudar={setAceito} /> : null}
                </>
              ) : null)}</Estado>
            </div>
          ) : null}
          <Texto nome="codigo" rotulo="Código do aplicativo autenticador" erros={erros} valor={codigo} mudar={setCodigo} inputMode="numeric" maxLength={10} inteiro />
        </>
      )}
    </ModalForm>
  );
}

/** Leva quem mantém condições anteriores às condições atuais, sem trocar ninguém de plano. Também usada em «Custos». */
export function RealinharPlano({ codigo, nome, fechar, feito }: Omit<Janela, "recarregar"> & { codigo: string; nome: string }) {
  const toast = useToast();
  const [aceito, setAceito] = useState(false);
  const previa = useCarga(() => post<Previa>(`/plataforma/planos/${codigo}/previa`, { acao: "realinhar" }), [codigo]);
  const p = previa.dados;
  return (
    <ModalForm id="m-realinhar" titulo={`Aplicar condições atuais: ${nome}`} botao="Aplicar condições atuais" fechar={fechar} pronto={!!p && !previa.carregando && p.total > 0}
      texto="As empresas abaixo passam a ter os preços, limites e serviços atuais do plano. O que cada uma tinha fica no registro de auditoria."
      enviar={async (motivo) => {
        try {
          await post(`/plataforma/planos/${codigo}/realinhar`, { motivo, ...(p ? { aceitar_reducao: p.exige_confirmacao && aceito, versao: p.versao } : {}) });
        } catch (e) {
          if (previaVencida(e)) {
            setAceito(false);
            previa.recarregar();
          }
          throw e;
        }
        toast("Condições atuais aplicadas");
        feito();
      }}>
      {(erros) => (
        <div className="pl-cheio pl-previa">
          <Estado c={previa} linhas={2}>{(v) => (
            <>
              <Afetadas empresas={v.empresas} />
              {v.exige_confirmacao ? <Confirmacao erros={erros} marcado={aceito} mudar={setAceito} /> : null}
            </>
          )}</Estado>
        </div>
      )}
    </ModalForm>
  );
}

export function EditarServico({ servico, servicos, fechar, feito, recarregar }: Janela & { servico: Servico | null; servicos: Servico[] }) {
  const toast = useToast();
  const [codigo, setCodigo] = useState("");
  const [nome, setNome] = useState(servico?.nome ?? "");
  const [descricao, setDescricao] = useState(servico?.descricao ?? "");
  const [preco, setPreco] = useState(dinheiro(servico?.preco_mensal));
  const [ativo, setAtivo] = useState(servico?.ativo ?? true);
  const [depende, setDepende] = useState(servico?.depende ?? []);
  return (
    <ModalForm id="m-servico" aoDesatualizar={recarregar} larga titulo={servico ? `Editar ${servico.nome}` : "Novo serviço"} botao="Salvar" fechar={fechar}
      enviar={async (motivo) => {
        const erros: Erros = {};
        nomeECodigo(erros, nome, servico ? null : codigo, servicos);
        recusar(erros);
        await put(`/plataforma/servicos/${servico?.codigo ?? codigo}`, {
          nome: nome.trim(), descricao: descricao.trim(), preco_mensal: preco.trim() ? decimalApi(preco) : undefined, ordem: servico?.ordem ?? 100, ativo, depende, motivo,
          ...(servico ? { atualizado_em: servico.atualizado_em } : { novo: true }),
        });
        toast("Serviço salvo");
        feito(servico !== null && servico.ativo !== ativo);
      }}>
      {(erros) => (
        <>
          {servico ? null : <Texto nome="codigo" rotulo="Código" dica={DICA_CODIGO} erros={erros} valor={codigo} mudar={(v) => setCodigo(v.toLowerCase())} maxLength={32} data-foco />}
          <Texto nome="nome" rotulo="Nome" erros={erros} valor={nome} mudar={setNome} maxLength={60} />
          <Texto nome="descricao" rotulo="Descrição" erros={erros} valor={descricao} mudar={setDescricao} maxLength={300} inteiro />
          <Texto nome="preco_mensal" rotulo="Preço avulso por mês em reais" dica="Em branco ou zero: preço não definido." erros={erros} valor={preco} mudar={setPreco} inputMode="decimal" maxLength={20} />
          <div className="pl-cheio pl-grupo">
            <Marca name="ativo" marcado={ativo} mudar={setAtivo}>Serviço disponível para os planos</Marca>
          </div>
          <fieldset className="pl-cheio pl-grupo">
            <legend>Serviços exigidos no mesmo plano</legend>
            {servicos.filter((s) => s.codigo !== servico?.codigo && (s.ativo || depende.includes(s.codigo))).map((s) => (
              <Marca key={s.codigo} name="depende" aria-invalid={erros.depende ? true : undefined} marcado={depende.includes(s.codigo)}
                mudar={(v) => setDepende(v ? [...depende, s.codigo] : depende.filter((c) => c !== s.codigo))}>
                {s.nome}
              </Marca>
            ))}
            {erros.depende ? <span className="form-err">{erros.depende}</span> : null}
          </fieldset>
        </>
      )}
    </ModalForm>
  );
}

export function EditarDias({ atual, versao, fechar, feito, recarregar }: Janela & { atual: number; versao: string }) {
  const toast = useToast();
  const [dias, setDias] = useState(String(atual));
  const [lida, setLida] = useState({ dias: atual, versao });
  return (
    <ModalForm id="m-dias" titulo="Dias de teste" texto="Dias de teste concedidos a uma empresa nova no cadastro (1 a 90)." botao="Salvar" fechar={fechar}
      enviar={async (motivo) => {
        const n = Number(dias);
        if (!Number.isInteger(n) || n < 1 || n > 90) throw new ErroDeCampo({ dias: "Informe de 1 a 90 dias." });
        try {
          await put("/plataforma/teste-dias", { dias: n, versao: lida.versao, motivo });
        } catch (e) {
          if (!desatualizado(e)) throw e;
          // o digitado continua na janela e o próximo «Salvar» grava sobre a versão atual
          const agora = await get<Catalogo>("/plataforma/planos");
          recarregar();
          setLida({ dias: agora.teste_dias, versao: agora.teste_dias_versao });
          if (n === lida.dias) setDias(String(agora.teste_dias));
          throw new ErroDeCampo({ dias: `Alterado em outra janela: de ${lida.dias} para ${agora.teste_dias} dias. Nada foi gravado; salve outra vez para gravar o valor deste campo.` });
        }
        toast("Dias de teste salvos");
        feito();
      }}>
      {(erros) => <Texto nome="dias" rotulo="Dias" erros={erros} valor={dias} mudar={setDias} type="number" inputMode="numeric" min={1} max={90} inteiro data-foco />}
    </ModalForm>
  );
}
