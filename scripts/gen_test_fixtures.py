"""Rebuild small binary fixtures used by the Go validator tests.

Requires (dev only): python-docx, python-pptx, openpyxl, pypdf, Pillow.
Run from the repository root: python scripts/gen_test_fixtures.py
"""

from io import BytesIO
from pathlib import Path
from zipfile import ZIP_DEFLATED, ZipFile
import json
import re

from PIL import Image
from docx import Document
from docx.shared import Inches
from pptx import Presentation
from pptx.util import Inches as PptxInches
from openpyxl import Workbook
from pypdf import PdfWriter


ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "internal" / "core" / "testdata"


def make_image() -> bytes:
    img = Image.new("RGB", (24, 24), (31, 119, 180))
    buf = BytesIO()
    img.save(buf, format="PNG")
    return buf.getvalue()


def make_docx(path: Path) -> None:
    doc = Document()
    doc.add_heading("2026 年第三季度销售复盘", level=1)
    doc.add_paragraph("本报告汇总三个区域的销售结果，数据来自示例工作簿。")
    table = doc.add_table(rows=1, cols=3)
    table.rows[0].cells[0].text = "区域"
    table.rows[0].cells[1].text = "收入"
    table.rows[0].cells[2].text = "同比"
    for row in [("华东", "128", "+12%"), ("华南", "96", "+8%")]:
        cells = table.add_row().cells
        for i, value in enumerate(row):
            cells[i].text = value
    doc.add_picture(BytesIO(make_image()), width=Inches(0.5))
    doc.save(path)


def make_pptx(path: Path) -> None:
    prs = Presentation()
    layout = prs.slide_layouts[1]
    s1 = prs.slides.add_slide(layout)
    s1.shapes.title.text = "WorkBuddy 交付检查"
    s1.placeholders[1].text = "让“已完成”有证据\n1. 写验收标准\n2. 保存到独立输出目录\n3. 运行机检"
    s2 = prs.slides.add_slide(layout)
    s2.shapes.title.text = "下一步"
    s2.placeholders[1].text = "修复 FAIL，再逐条确认验收标准。"
    s2.shapes.add_picture(BytesIO(make_image()), PptxInches(7), PptxInches(5), width=PptxInches(1))
    prs.save(path)


def make_xlsx(path: Path, formulas: bool = False, error: bool = False) -> None:
    wb = Workbook()
    ws = wb.active
    ws.title = "销售数据"
    ws.append(["区域", "收入", "成本", "毛利"])
    ws.append(["华东", 128, 80, 48])
    ws.append(["华南", 96, 60, 36])
    ws.append(["西北", 64, 42, 22])
    if formulas:
        ws["B6"] = "=SUM(B2:B4)"
        ws["C6"] = "=SUM(C2:C4)"
    if error:
        # Deliberately write an OOXML error cell (not just a formula string).
        ws["D6"] = "#DIV/0!"
    wb.save(path)
    if error:
        # openpyxl writes strings as t="s". Convert D6 to a real error cell.
        tmp = path.with_suffix(".fixed.xlsx")
        with ZipFile(path, "r") as zin, ZipFile(tmp, "w", ZIP_DEFLATED) as zout:
            for item in zin.infolist():
                data = zin.read(item.filename)
                if item.filename == "xl/worksheets/sheet1.xml":
                    text = data.decode("utf-8")
                    text = re.sub(
                        r'<c r="D6"[^>]*>.*?</c>',
                        '<c r="D6" t="e"><v>#DIV/0!</v></c>',
                        text,
                        count=1,
                    )
                    data = text.encode("utf-8")
                zout.writestr(item, data)
        tmp.replace(path)


def make_pdf(path: Path) -> None:
    writer = PdfWriter()
    writer.add_blank_page(width=595, height=842)
    writer.add_blank_page(width=595, height=842)
    writer.add_metadata({"/Title": "WBDK test fixture"})
    with path.open("wb") as f:
        writer.write(f)


def main() -> None:
    OUT.mkdir(parents=True, exist_ok=True)
    make_docx(OUT / "valid.docx")
    make_pptx(OUT / "valid.pptx")
    make_xlsx(OUT / "valid.xlsx")
    make_xlsx(OUT / "formula.xlsx", formulas=True)
    make_xlsx(OUT / "formula_error.xlsx", error=True)
    make_pdf(OUT / "valid.pdf")
    (OUT / "valid.csv").write_text("区域,收入,成本\n华东,128,80\n华南,96,60\n", encoding="utf-8")
    (OUT / "valid.json").write_text(json.dumps({"report": "ok", "rows": 3}, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (OUT / "valid.md").write_text("# 交付检查\n\n- 验收标准\n- 输出路径\n", encoding="utf-8")
    (OUT / "placeholders.md").write_text("# 待补充\n\nTODO: 请补充结论。\n", encoding="utf-8")
    (OUT / "not_a_docx.docx").write_bytes(b"this is not a zip file")
    (OUT / "empty.txt").write_bytes(b"")


if __name__ == "__main__":
    main()
