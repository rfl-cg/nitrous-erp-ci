// Leitor de código em WebAssembly (barcode-detector + zxing-wasm, MIT), igual ao `BarcodeDetector` do navegador. Só é importado por
// `detector.ts` sob demanda, então fica fora do JS inicial. O `.wasm` sai do próprio build (alias `zxing-reader.wasm` no vite.config.ts)
// em vez do CDN que a biblioteca usa por padrão: funciona sem internet e sem abrir exceção no CSP.
import { BarcodeDetector, setZXingModuleOverrides, type BarcodeFormat } from "barcode-detector/ponyfill";
import wasm from "zxing-reader.wasm?url";
import type { Detector } from "./detector";

export function criarDetectorWasm(formatos: string[]): Detector {
  setZXingModuleOverrides({ locateFile: (arquivo: string, prefixo: string) => (arquivo.endsWith(".wasm") ? wasm : prefixo + arquivo) });
  return new BarcodeDetector({ formats: formatos as BarcodeFormat[] });
}
