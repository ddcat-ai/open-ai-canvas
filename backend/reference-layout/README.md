# Reference text-layer runtime

This module is connected to the versioned reference-detail candidate. It is not yet deployed.
It separates OCR geometry from replacement copy, rejects incomplete slot mappings, removes
source lettering locally, and renders replacements inside the source polygons. Images and
coordinates remain untrusted; dimensions, byte limits, polygons, slot coverage, and text
length are validated. It does not identify product regions or prove product fidelity.

`finalize` independently detects and removes generated text, keeps recognized own-product
marks outside approved copy slots, and draws the approved text at the reference coordinates.
It rejects an output aspect ratio that differs by more than 2%. Missed OCR text, false OCR
regions, textured backgrounds, unsupported font styles, and product geometry remain separate
quality risks. The worker stages the upstream image before processing. The completed PNG
is cached beside that original until durable storage succeeds. A storage retry reuses the
same PNG; a layout retry uses the original, without submitting another image generation.

Evaluated engine: RapidOCR ONNX Runtime 1.4.4, with ONNX Runtime 1.20.1.
The newer ONNX Runtime wheel encountered a native import failure in the local runtime;
the Linux image fixes the evaluated dependency set in `requirements.lock`. Its build
verifies the three model hashes in `model-manifest.json`.

Open-source provenance:

- RapidAI/RapidOCR: Apache-2.0; engine and ONNX conversion of PaddleOCR models.
  https://github.com/RapidAI/RapidOCR
- PaddlePaddle/PaddleOCR: Apache-2.0; upstream PP-OCR model weights.
  https://github.com/PaddlePaddle/PaddleOCR
- OpenCV: Apache-2.0; local masks, inpainting, and perspective mapping.
  https://github.com/opencv/opencv
- Pillow: HPND; image decoding and glyph rendering.
  https://github.com/python-pillow/Pillow

The Linux runtime uses Debian's Noto Sans CJK Bold (SIL Open Font License 1.1).
The Windows font used for local experiments is not copied or distributed. No reference artwork, credentials,
production data, or generated user images belong in this directory.

`server.py` exposes `/health` and bounded POST `/v1/layout` for analyze/validate/compose/finalize.
It accepts image bytes, never file paths or remote URLs. Only one OCR request runs at
a time; busy calls return 503. The Go caller retries within a bounded deadline.
The service must stay on the trusted backend network without a published host port.
Use `compose.yml` with a verified image digest and the existing backend network.
Configure `CANVAS_REFERENCE_LAYOUT_URL=http://reference-layout:8087` on both API and worker.
The optional `REFERENCE_LAYOUT_FONT` must name an installed font; startup fails if absent.
New reference analysis refuses to start if the backend endpoint is not configured.
Font fit is checked while planning, before image admission. Product printing is excluded
from the editorial text layer; its final location belongs to the uploaded product identity.
The pixel limit is 20 million, including square 4K outputs. Oversized explicit output
dimensions are rejected by the backend before generation.

Run the runtime before enabling the new frontend and drain old worker generations before
admitting new versioned jobs. Old in-flight tasks retain their original contract. This
module adds no database migration. Rollback must retain the runtime for already admitted
text-layer jobs and must not let old workers claim those jobs.

Run `python -m unittest discover -s backend/reference-layout` in an environment containing
NumPy, OpenCV, and Pillow. OCR acceptance additionally requires the actual reference
and actual product images; synthetic tests do not establish visual quality.
