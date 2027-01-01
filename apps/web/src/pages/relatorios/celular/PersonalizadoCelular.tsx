// Montador de relatório personalizado no celular: o resultado primeiro; campos, filtros e agrupamento em folhas; salvar no
// pé da tela e o restante em «Mais ações». Os blocos vêm prontos da tela (`Personalizados.tsx`): as regras são as mesmas.
import { CalendarCheck, Columns, CopySimple, DotsThreeVertical, FileXls, FloppyDisk, Funnel, Printer, TreeStructure } from "@phosphor-icons/react";
import { useState, type ReactNode } from "react";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import "../relatorios.css";
import "./relatorios-celular.css";

export type PersonalizadoCelularProps = {
  /** Marca de impressão controlada: fica como filha direta de `.rel-raiz`, onde o CSS de bloqueio a procura. */
  marca: ReactNode;
  titulo: string;
  subtitulo: string;
  aoVoltar: () => void;
  avisos: ReactNode;
  campos: ReactNode;
  filtros: ReactNode;
  agrupar: ReactNode;
  abas: ReactNode;
  resultado: ReactNode;
  totalCampos: number;
  totalFiltros: number;
  salvar?: { rotulo: string; desabilitado: boolean; aoTocar: () => void };
  duplicar?: () => void;
  agendar?: { desabilitado: boolean; motivo?: string; aoTocar: () => void };
  podeImprimir: boolean;
  imprimir: () => void;
  podeExportar: boolean;
  exportar: (formato: "xlsx" | "csv") => void;
};

export default function PersonalizadoCelular(p: PersonalizadoCelularProps) {
  const [folha, setFolha] = useState<"" | "campos" | "filtros" | "agrupar" | "exportar" | "mais">("");
  const fechar = () => setFolha("");
  const arquivos: AcaoDaFolha[] = [
    { rotulo: "Planilha (.xlsx)", icone: FileXls, testid: "pers-exportar-xlsx", desabilitada: !p.podeExportar, aoTocar: () => p.exportar("xlsx") },
    { rotulo: "CSV", icone: FileXls, testid: "pers-exportar-csv", desabilitada: !p.podeExportar, aoTocar: () => p.exportar("csv") },
  ];
  const mais: AcaoDaFolha[] = [
    { rotulo: "Imprimir / salvar PDF", icone: Printer, testid: "pers-imprimir", desabilitada: !p.podeImprimir, aoTocar: p.imprimir },
    ...(p.agendar ? [{ rotulo: "Agendar envio", icone: CalendarCheck, testid: "pers-agendar", desabilitada: p.agendar.desabilitado, motivo: p.agendar.motivo, aoTocar: p.agendar.aoTocar }] : []),
    // sem «Salvar» nem «Duplicar», «Exportar» é o botão principal do pé e não se repete aqui
    ...(p.salvar && p.duplicar ? [{ rotulo: "Duplicar para mim", icone: CopySimple, testid: "pers-duplicar", aoTocar: p.duplicar }] : []),
  ];
  const exportar = { rotulo: "Exportar", icone: FileXls, testid: "pers-exportar", aoTocar: () => setFolha("exportar") };
  const principal = p.salvar
    ? { rotulo: p.salvar.rotulo, icone: FloppyDisk, testid: "pers-salvar", desabilitado: p.salvar.desabilitado, aoTocar: p.salvar.aoTocar }
    : p.duplicar
      ? { rotulo: "Duplicar para mim", icone: CopySimple, testid: "pers-duplicar", aoTocar: p.duplicar }
      : exportar;
  return (
    <div className="rel-raiz rel16-cel" data-formulario="">
      {p.marca}
      <Tela
        nome="relatorio-personalizado"
        topo={<Topo titulo={p.titulo} testidTitulo="personalizado-titulo" subtitulo={p.subtitulo} aoTocarSubtitulo={() => setFolha("filtros")} aoVoltar={p.aoVoltar} />}
        rodape={
          <RodapeTarefa secundaria={principal === exportar ? undefined : exportar} acao={principal}>
            <button type="button" className="cel-topo-bt" aria-label="Mais ações" aria-haspopup="dialog" data-testid="pers-mais" onClick={() => setFolha("mais")}>
              <DotsThreeVertical aria-hidden="true" />
            </button>
          </RodapeTarefa>
        }
      >
        <div className="rel16-barra-acoes rel-noprint">
          <button type="button" className="btn" aria-haspopup="dialog" data-testid="pers-abrir-campos" onClick={() => setFolha("campos")}>
            <Columns className="ic" /> Campos ({p.totalCampos})
          </button>
          <button type="button" className="btn" aria-haspopup="dialog" data-testid="pers-abrir-filtros" onClick={() => setFolha("filtros")}>
            <Funnel className="ic" /> Filtros{p.totalFiltros > 0 ? ` (${p.totalFiltros})` : ""}
          </button>
          <button type="button" className="btn" aria-haspopup="dialog" data-testid="pers-abrir-agrupar" onClick={() => setFolha("agrupar")}>
            <TreeStructure className="ic" /> Agrupar e calcular
          </button>
        </div>
        {p.avisos}
        <div className="rel16-abas-wrap rel-noprint">{p.abas}</div>
        <div className="rel16-folha-stack">{p.resultado}</div>
      </Tela>
      <Folha aberta={folha === "campos"} titulo="Campos" onFechar={fechar}>
        {p.campos}
      </Folha>
      <Folha aberta={folha === "filtros"} titulo="Filtros e período" onFechar={fechar}>
        <div className="rel-ctrl">{p.filtros}</div>
      </Folha>
      <Folha aberta={folha === "agrupar"} titulo="Agrupar e calcular" onFechar={fechar}>
        <div className="rel-ctrl">{p.agrupar}</div>
      </Folha>
      <FolhaDeAcoes aberta={folha === "exportar"} titulo="Exportar" onFechar={fechar} acoes={arquivos} />
      <FolhaDeAcoes aberta={folha === "mais"} onFechar={fechar} acoes={mais} />
    </div>
  );
}
