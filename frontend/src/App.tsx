import { FormEvent, Fragment, ReactNode, type ChangeEvent, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent, useEffect, useRef, useState } from 'react'
import * as Management from '../bindings/example.com/mga-omr-scanner/internal/management/service'
import type { Student, Input as StudentInput } from '../bindings/example.com/mga-omr-scanner/internal/students/models'
import type { Exam, Input as ExamInput, Template } from '../bindings/example.com/mga-omr-scanner/internal/exams/models'
import type { AnswerKey, ItemInput } from '../bindings/example.com/mga-omr-scanner/internal/answerkeys/models'
import type { Device } from '../bindings/example.com/mga-omr-scanner/internal/scanner/models'
import type { Definition } from '../bindings/example.com/mga-omr-scanner/internal/template/models'
import type { OMRLearningStatus } from '../bindings/example.com/mga-omr-scanner/internal/management/models'
import type { PDFDocumentProxy } from 'pdfjs-dist'
import pdfWorkerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url'

type Page = 'dashboard' | 'students' | 'exams' | 'keys' | 'scan' | 'verify' | 'results' | 'settings'

async function renderPDFPage(pdfDocument: PDFDocumentProxy, pageNumber: number, dpi = 600) {
  const page = await pdfDocument.getPage(pageNumber)
  let scale = dpi / 72
  let viewport = page.getViewport({ scale })
  const pixels = viewport.width * viewport.height
  if (pixels > 48_000_000) {
    scale *= Math.sqrt(48_000_000 / pixels)
    viewport = page.getViewport({ scale })
  }
  const canvas = window.document.createElement('canvas')
  canvas.width = Math.ceil(viewport.width)
  canvas.height = Math.ceil(viewport.height)
  const context = canvas.getContext('2d')
  if (!context) throw new Error('Canvas tidak tersedia untuk merender halaman PDF.')
  await page.render({ canvas, canvasContext: context, viewport }).promise
  return canvas.toDataURL('image/jpeg', 0.94)
}

type SectionImage = { section: 'A' | 'B' | 'C'; label: string; dataUrl: string }

async function sliceAnswerSections(dataUrl: string, definition: Definition): Promise<SectionImage[]> {
  const source = new Image()
  source.src = dataUrl
  await source.decode()
  const pageWidth = definition.page.width
  const pageHeight = definition.page.height
  if (pageWidth <= 0 || pageHeight <= 0 || !definition.areas?.length) throw new Error('Area bagian jawaban tidak tersedia di template.')
  const scaleX = source.naturalWidth / pageWidth
  const scaleY = source.naturalHeight / pageHeight
  const sections: SectionImage[] = []
  const labels = { A: 'PG single', B: 'PG campuran', C: 'Kompleks' } as const
  for (const section of ['A', 'B', 'C'] as const) {
    const areas = definition.areas.filter((area) => area.section === section)
    if (!areas.length) continue
    const left = Math.max(0, Math.min(...areas.map((area) => area.x)) - 22)
    const top = Math.max(0, Math.min(...areas.map((area) => area.y)) - (section === 'C' ? 42 : 32))
    const right = Math.min(pageWidth, Math.max(...areas.map((area) => area.x + area.width)) + 22)
    const bottom = Math.min(pageHeight, Math.max(...areas.map((area) => area.y + area.height)) + 18)
    const x = Math.round(left * scaleX)
    const y = Math.round(top * scaleY)
    const width = Math.max(1, Math.min(source.naturalWidth - x, Math.round((right - left) * scaleX)))
    const height = Math.max(1, Math.min(source.naturalHeight - y, Math.round((bottom - top) * scaleY)))
    const canvas = window.document.createElement('canvas')
    canvas.width = width
    canvas.height = height
    const context = canvas.getContext('2d')
    if (!context) throw new Error(`Canvas crop bagian ${section} tidak tersedia.`)
    context.drawImage(source, x, y, width, height, 0, 0, width, height)
    sections.push({ section, label: labels[section], dataUrl: canvas.toDataURL('image/jpeg', 0.96) })
  }
  return sections
}

const navigation: { id: Page; label: string; mark: string; section: string }[] = [
  { id: 'dashboard', label: 'Dashboard', mark: '01', section: 'RUANG KERJA' },
  { id: 'students', label: 'Data siswa', mark: '02', section: 'RUANG KERJA' },
  { id: 'exams', label: 'Manajemen ujian', mark: '03', section: 'RUANG KERJA' },
  { id: 'keys', label: 'Kunci jawaban', mark: '04', section: 'PEMERIKSAAN' },
  { id: 'scan', label: 'Scan jawaban', mark: '05', section: 'PEMERIKSAAN' },
  { id: 'verify', label: 'Verifikasi', mark: '06', section: 'PEMERIKSAAN' },
  { id: 'results', label: 'Hasil & analisis', mark: '07', section: 'LAPORAN' },
  { id: 'settings', label: 'Pengaturan', mark: '08', section: 'SISTEM' },
]

const inputClass = 'form-control w-full border border-[#71817b] bg-[#101719] px-3 py-2.5 text-sm text-[#f1f5f2] placeholder:text-[#a2b1ab] focus:border-[#b4ebc5]'
const primaryButton = 'min-h-11 border border-[#9edbb2] bg-[#b4ebc5] px-4 py-2 text-sm font-semibold text-[#14251b] hover:bg-[#cbf2d6] active:bg-[#91d2a8] disabled:cursor-not-allowed disabled:opacity-60'
const secondaryButton = 'min-h-11 border border-[#71817b] bg-[#1b2727] px-4 py-2 text-sm font-medium text-[#e1eae5] hover:border-[#a4dcb7] hover:bg-[#253331] active:bg-[#263430] disabled:cursor-not-allowed disabled:opacity-60'

function categoryChoices(questionNumber: number) {
  if ([8, 20, 29].includes(questionNumber)) return ['Benar', 'Salah']
  if ([14, 35].includes(questionNumber)) return ['Sesuai', 'Tidak Sesuai']
  return []
}

function hydrateAnswerItems<T extends { sectionCode: string; correctAnswers: string[] | null }>(rows: T[] | null | undefined) {
  return (rows ?? []).map((item) => ({
    ...item,
    targetChoiceCount: item.sectionCode === 'B' ? (item.correctAnswers?.length ?? 0) : 0,
  }))
}

function App() {
  const [page, setPage] = useState<Page>('dashboard')
  const [mobileMenu, setMobileMenu] = useState(false)
  const [notice, setNotice] = useState(false)
  const [studentCount, setStudentCount] = useState<number | null>(null)
  const [studentLoadError, setStudentLoadError] = useState(false)
  const closeMenuRef = useRef<HTMLButtonElement>(null)
  const menuTriggerRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (!mobileMenu) return
    closeMenuRef.current?.focus()
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setMobileMenu(false)
        menuTriggerRef.current?.focus()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [mobileMenu])

  useEffect(() => {
    setStudentLoadError(false)
    Management.ListStudents('').then((students) => setStudentCount(students?.length ?? 0)).catch(() => { setStudentCount(null); setStudentLoadError(true) })
  }, [page])

  const openPage = (next: Page) => {
    setPage(next)
    setMobileMenu(false)
    setNotice(false)
  }
  const pageLabel = navigation.find((item) => item.id === page)?.label ?? 'Dashboard'

  return (
    <div className="app-frame min-h-screen bg-[#101719] text-[#e8efec] md:grid md:grid-cols-[250px_minmax(0,1fr)]">
      {mobileMenu && <button aria-label="Tutup menu" className="fixed inset-0 z-30 bg-black/65 md:hidden" onClick={() => { setMobileMenu(false); menuTriggerRef.current?.focus() }} />}
      <aside className={`sidebar flex flex-col border-b border-[#71817b] bg-[#151e20] md:sticky md:top-0 md:h-screen md:border-b-0 md:border-r ${mobileMenu ? 'mobile-menu-open' : ''}`}>
        <div className="brand-lockup flex items-center gap-3 px-5 py-5">
          <div><p className="text-sm font-semibold tracking-wide text-[#f4f5eb]">MGA OMR</p><p className="mt-0.5 text-[11px] text-[#b4c1bc]">Pusat pemeriksaan</p></div>
          <button ref={closeMenuRef} className={`ml-auto min-h-11 min-w-11 border border-[#71817b] text-lg text-[#e8efec] hover:bg-[#253331] md:hidden`} aria-label="Tutup menu navigasi" onClick={() => { setMobileMenu(false); menuTriggerRef.current?.focus() }}>×</button>
        </div>

        <div className="mx-4 mb-5 border border-[#71817b] bg-[#101719] px-3 py-3">
          <div className="flex items-center justify-between gap-2"><span className="text-[10px] font-semibold tracking-[0.14em] text-[#bdc9c4]">PENYIMPANAN</span><span className="text-[10px] font-medium text-[#c3d1ca]">LOKAL</span></div>
          <p className="mt-2 text-xs text-[#d7e1dd]">Data berada di perangkat ini</p>
        </div>

        <nav id="primary-navigation" aria-label="Navigasi utama" className="flex-1 overflow-y-auto px-3 pb-4">
          {['RUANG KERJA', 'PEMERIKSAAN', 'LAPORAN', 'SISTEM'].map((section) => <div className="mb-4" key={section}>
            <p className="px-2 pb-2 text-[10px] font-semibold tracking-[0.16em] text-[#a7b5af]">{section}</p>
            <div className="space-y-1">{navigation.filter((item) => item.section === section).map((item) => <button aria-current={page === item.id ? 'page' : undefined} className={`nav-item flex min-h-11 w-full items-center gap-3 border-l-[3px] px-2.5 text-left text-[13px] transition-colors ${page === item.id ? 'border-[#b4ebc5] bg-[#23332e] font-medium text-white' : 'border-transparent text-[#c4d0cb] hover:bg-[#202c2c] hover:text-white'} active:bg-[#263430]`} key={item.id} onClick={() => openPage(item.id)}><span className={`w-5 font-mono text-[10px] ${page === item.id ? 'text-[#c2edce]' : 'text-[#9eada7]'}`} aria-hidden="true">{item.mark}</span>{item.label}</button>)}</div>
          </div>)}
        </nav>

        <div className="border-t border-[#71817b] px-5 py-4"><p className="text-[10px] font-medium tracking-[0.12em] text-[#b0beb8]">MGA OMR SCANNER</p><p className="mt-1 text-[11px] text-[#b4c1bc]">Fondasi aplikasi · v0.1.0</p></div>
      </aside>

      <main className="min-w-0">
        <header className="topbar flex min-h-[68px] items-center justify-between border-b border-[#71817b] px-4 md:px-9">
          <div className="flex items-center gap-3"><button ref={menuTriggerRef} className={`${secondaryButton} md:hidden`} aria-expanded={mobileMenu} aria-controls="primary-navigation" onClick={() => setMobileMenu(true)}>Menu</button><span className="hidden font-mono text-[11px] text-[#b0c0b9] sm:inline">RUANG /</span><h1 className="text-sm font-medium text-[#edf3ef]">{pageLabel}</h1></div>
          <div className="flex items-center gap-3"><span className="hidden text-xs text-[#b6c3be] sm:inline">Mode lokal</span><button className={`icon-button grid min-h-11 min-w-11 place-items-center border border-[#71817b] text-[#e5eee9] hover:border-[#b4ebc5] hover:bg-[#1c2928] active:bg-[#263430]`} aria-label="Tentang status aplikasi" aria-expanded={notice} onClick={() => setNotice(!notice)}><span className="font-mono text-sm" aria-hidden="true">i</span></button></div>
        </header>
        {notice && <div className="mx-4 mt-4 border-l-2 border-[#b4ebc5] bg-[#1c2928] px-4 py-3 text-sm text-[#e1eae5] md:mx-9" role="status">Aplikasi berjalan dalam mode lokal. Data disimpan pada perangkat ini.</div>}
        {page === 'dashboard' && <Dashboard openPage={openPage} studentCount={studentCount} studentLoadError={studentLoadError} />}
        {page === 'students' && <StudentsPage />}
        {page === 'exams' && <ExamsPage />}
        {page === 'keys' && <AnswerKeysPage />}
        {page === 'scan' && <ScanPage />}
        {page === 'verify' && <VerificationPage />}
        {page === 'results' && <ResultsPage openPage={openPage} />}
        {page === 'settings' && <OMRLearningPage />}
        {!['dashboard', 'students', 'exams', 'keys', 'scan', 'verify', 'results', 'settings'].includes(page) && <ComingSoon pageLabel={pageLabel} openPage={openPage} />}
      </main>
    </div>
  )
}

function Dashboard({ openPage, studentCount, studentLoadError }: { openPage: (page: Page) => void; studentCount: number | null; studentLoadError: boolean }) {
  const [exams, setExams] = useState<Exam[] | null>(null)
  const [scanSheets, setScanSheets] = useState<NonNullable<Awaited<ReturnType<typeof Management.ListScannedSheets>>> | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let active = true
    Management.ListExams('').then(async (rows) => {
      const examRows = rows ?? []
      const histories = await Promise.all(examRows.map((exam) => Management.ListScannedSheets(exam.id)))
      if (!active) return
      setExams(examRows)
      setScanSheets(histories.flatMap((history) => history ?? []).sort((a, b) => b.scannedAt.localeCompare(a.scannedAt)))
    }).catch((err: Error) => { if (active) { setError(err.message || 'Ringkasan scan gagal dimuat.'); setExams([]); setScanSheets([]) } })
    return () => { active = false }
  }, [])
  const reviewCount = scanSheets?.reduce((sum, sheet) => sum + sheet.reviewCount, 0) ?? 0
  const recentSessions = Array.from(new Map((scanSheets ?? []).map((sheet) => [sheet.sessionId, sheet])).values()).slice(0, 5)
  return <div className="dashboard-content mx-auto max-w-[1320px] px-4 py-7 md:px-9 md:py-10">
    <section className="dashboard-heading grid gap-8 border-b border-[#71817b] pb-8 lg:grid-cols-[minmax(0,1fr)_280px] lg:items-end"><div><p className="section-kicker mb-3 font-mono text-[11px] tracking-[0.15em] text-[#b4ebc5]">PANEL PENGAWAS · 2026/27</p><h2 className="max-w-[660px] text-[clamp(2rem,4vw,3.5rem)] font-medium leading-[1.08] tracking-[-0.045em] text-[#f3f3e9]">Lembar tertata.<br /><span className="text-[#a4dcb7]">Hasil bisa dipercaya.</span></h2><p className="mt-4 max-w-[510px] text-sm leading-6 text-[#bdc9c4]">Pantau ujian, siapkan data siswa, dan kelola kunci jawaban sebelum memulai pemeriksaan.</p></div><div className="session-stamp border border-[#71817b] bg-[#151e20] p-4"><div className="flex items-center justify-between"><span className="font-mono text-[10px] tracking-[0.12em] text-[#bac7c2]">PERSIAPAN UJIAN</span></div><p className="mt-3 text-sm font-medium text-[#e0e9e4]">{exams === null ? 'Memuat ujian…' : `${exams.length} ujian terdaftar`}</p><button className="mt-3 min-h-11 text-xs font-medium text-[#c6efd1] underline decoration-[#82ae8d] underline-offset-4 hover:text-white active:text-[#a4dcb7]" onClick={() => openPage('exams')}>Buka manajemen ujian</button></div></section>
    {(error || studentLoadError) && <p className="mt-4 border border-[#e2a29b] bg-[#351f1d] p-3 text-sm text-[#ffe2df]" role="alert">Ringkasan gagal dimuat{error ? `: ${error}` : '.'} Muat ulang aplikasi untuk mencoba lagi.</p>}
    <section className="mt-7" aria-labelledby="overview-title"><div className="mb-3 flex items-center justify-between"><h3 id="overview-title" className="text-xs font-semibold tracking-wide text-[#e1eae5]">Ringkasan saat ini</h3><span className="font-mono text-[10px] text-[#bac7c2]">DATA LOKAL</span></div><div className="summary-grid grid border-l border-t border-[#71817b] sm:grid-cols-2 xl:grid-cols-4">{[{ label: 'Ujian tersedia', value: exams === null ? 'Memuat' : String(exams.length), note: 'Tersimpan di perangkat', action: 'exams' as Page }, { label: 'Data siswa', value: studentCount === null ? (studentLoadError ? 'Gagal' : 'Memuat') : String(studentCount), note: 'Siswa terdaftar', action: 'students' as Page }, { label: 'Lembar dipindai', value: scanSheets === null ? 'Memuat' : String(scanSheets.length), note: 'Lembar hasil scan tersimpan', action: 'results' as Page }, { label: 'Perlu verifikasi', value: scanSheets === null ? 'Memuat' : String(reviewCount), note: 'Jawaban menunggu pemeriksaan', action: 'verify' as Page }].map((metric) => <button className="metric-cell min-h-[130px] border-b border-r border-[#71817b] bg-[#151e20] p-4 text-left hover:bg-[#1b2727] active:bg-[#263430] sm:p-5" key={metric.label} onClick={() => openPage(metric.action)}><span className="block text-xs text-[#c1cdc8]">{metric.label}</span><span className="mt-4 block font-mono text-2xl font-medium text-[#c6efd1]">{metric.value}</span><span className="mt-2 block text-[11px] text-[#b0beb8]">{metric.note}</span></button>)}</div></section>
    <section className="mt-8 grid gap-5 lg:grid-cols-[minmax(0,1.35fr)_minmax(260px,0.65fr)]">
      <div className="activity-panel border border-[#71817b] bg-[#151e20]">
        <div className="flex items-center justify-between border-b border-[#71817b] px-5 py-4"><div><p className="font-mono text-[10px] tracking-[0.12em] text-[#bac7c2]">AKTIVITAS</p><h3 className="mt-1 text-sm font-medium text-[#e6eee9]">Sesi terbaru</h3></div><span className="border border-[#71817b] px-2 py-1 font-mono text-[10px] text-[#c0ccc7]">{scanSheets === null ? '…' : `${new Set(scanSheets.map((sheet) => sheet.sessionId)).size} SESI`}</span></div>
        <div className="min-h-[148px] px-5 py-5">
          {scanSheets === null ? <p className="text-sm text-[#c6efd1]" role="status">Memuat riwayat scan…</p> : recentSessions.length === 0 ? <><p className="text-sm text-[#e0e9e4]">Belum ada aktivitas pemindaian</p><p className="mt-1 max-w-md text-xs leading-5 text-[#bdc9c4]">Riwayat sesi akan muncul di sini setelah scan tersimpan.</p></> : <ul className="divide-y divide-[#34413d]">{recentSessions.map((sheet) => <li key={sheet.sessionId} className="flex flex-wrap items-center justify-between gap-2 py-3 first:pt-0"><div><p className="text-sm text-[#e0e9e4]">{sheet.studentName || sheet.source || `Lembar #${sheet.sheetId}`}</p><p className="mt-1 text-[11px] text-[#bdc9c4]">{sheet.source} · {sheet.scannedAt}</p></div><span className="text-xs text-[#c6efd1]">{sheet.answerCount} jawaban</span></li>)}</ul>}
          <button className={`${secondaryButton} mt-4`} onClick={() => openPage('results')}>Buka hasil scan</button>
        </div>
      </div>
      <div className="integrity-panel flex flex-col justify-between border border-[#71817b] bg-[#192321] p-5"><div><p className="font-mono text-[10px] tracking-[0.12em] text-[#bac7c2]">PRINSIP PEMBACAAN</p><h3 className="mt-3 text-lg font-medium leading-snug text-[#e9efe8]">Tanda yang ragu, masuk verifikasi.</h3><p className="mt-2 text-xs leading-5 text-[#c1cdc8]">Jawaban yang tidak meyakinkan tidak diputuskan otomatis.</p></div><button className="mt-6 min-h-11 self-start border-b border-[#95c6a2] pb-1 text-xs font-medium text-[#c6efd1] hover:text-white active:text-[#a4dcb7]" onClick={() => openPage('verify')}>Buka antrean verifikasi <span aria-hidden="true">↗</span></button></div>
    </section>
  </div>
}

function PageHeading({ kicker, title, description, action }: { kicker: string; title: string; description: string; action?: ReactNode }) {
  return <div className="mb-7 flex flex-col gap-4 border-b border-[#71817b] pb-6 sm:flex-row sm:items-end sm:justify-between"><div><p className="font-mono text-[11px] tracking-[0.15em] text-[#b4ebc5]">{kicker}</p><h2 id="page-title" className="mt-2 text-3xl font-medium tracking-tight text-[#f3f3e9]">{title}</h2><p className="mt-2 max-w-2xl text-sm leading-6 text-[#bdc9c4]">{description}</p></div>{action}</div>
}

function StudentsPage() {
  const [rows, setRows] = useState<Student[]>([])
  const [query, setQuery] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [saving, setSaving] = useState(false)
  const [downloadingStudentTemplate, setDownloadingStudentTemplate] = useState(false)
  const [editing, setEditing] = useState<Student | null>(null)
  const [form, setForm] = useState<StudentInput>({ fullName: '', nisn: '', participantNumber: '', className: '' })
  const [reload, setReload] = useState(0)
  const load = () => { setLoading(true); setError(''); Management.ListStudents(query).then((data) => setRows(data ?? [])).catch((err: Error) => setError(err.message || 'Data siswa gagal dibaca.')).finally(() => setLoading(false)) }
  useEffect(() => { load() }, [query, reload])
  const clearForm = () => { setEditing(null); setForm({ fullName: '', nisn: '', participantNumber: '', className: '' }) }
  const submit = async (event: FormEvent) => { event.preventDefault(); setSaving(true); setError(''); setMessage(''); try { if (editing) await Management.UpdateStudent(editing.id, form); else await Management.CreateStudent(form); clearForm(); setMessage(editing ? 'Data siswa diperbarui.' : 'Siswa ditambahkan.'); setReload((value) => value + 1) } catch (err) { setError((err as Error).message || 'Data siswa gagal disimpan.') } finally { setSaving(false) } }
  const edit = (student: Student) => { setEditing(student); setForm({ fullName: student.fullName, nisn: student.nisn, participantNumber: student.participantNumber, className: student.className }) }
  const remove = async (student: Student) => { if (!window.confirm(`Hapus data ${student.fullName}?`)) return; setError(''); setMessage(''); try { await Management.DeleteStudent(student.id); setMessage('Data siswa dihapus.'); setReload((value) => value + 1) } catch (err) { setError((err as Error).message || 'Data siswa gagal dihapus.') } }
  const importFile = async () => { setError(''); setMessage(''); try { const path = await Management.ChooseStudentImportFile(); if (!path) return; const result = await Management.ImportStudents(path); setMessage(`${result.imported} data siswa berhasil diimpor.`); setReload((value) => value + 1) } catch (err) { setError((err as Error).message || 'Impor gagal. Periksa format file dan data duplikat.') } }
  const downloadTemplate = async () => {
    setError(''); setMessage(''); setDownloadingStudentTemplate(true)
    try {
      const file = await Management.DownloadStudentImportTemplate()
      const binary = window.atob(file.dataBase64)
      const bytes = Uint8Array.from(binary, (character) => character.charCodeAt(0))
      const url = URL.createObjectURL(new Blob([bytes], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }))
      const link = window.document.createElement('a'); link.href = url; link.download = file.fileName; link.click(); window.setTimeout(() => URL.revokeObjectURL(url), 1000)
      setMessage('Template data siswa berhasil diunduh.')
    } catch (err) { setError((err as Error).message || 'Template data siswa gagal dibuat.') }
    finally { setDownloadingStudentTemplate(false) }
  }
  return <section className="management-page mx-auto max-w-[1320px] px-4 py-7 md:px-9 md:py-9">
    <PageHeading kicker="DATA SEKOLAH · 01" title="Data siswa" description="Kelola identitas peserta dan impor daftar siswa. NISN dan nomor peserta tetap opsional sampai kebijakan sekolah ditetapkan." action={<div className="flex flex-wrap gap-2"><button type="button" className={secondaryButton} onClick={() => void downloadTemplate()} disabled={downloadingStudentTemplate}>{downloadingStudentTemplate ? "Menyiapkan template..." : "Unduh template Excel"}</button><button type="button" className={secondaryButton} onClick={importFile}>Impor CSV / XLSX</button></div>} />
    {error && <p role="alert" className="mb-4 border border-[#e2a29b] bg-[#351f1d] p-3 text-sm text-[#ffe2df]">{error}</p>}{message && <p role="status" className="mb-4 border border-[#9edbb2] bg-[#1d3028] p-3 text-sm text-[#e1f5e7]">{message}</p>}
    <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_320px]">
      <div className="min-w-0 border border-[#71817b] bg-[#151e20]"><div className="flex flex-col gap-3 border-b border-[#71817b] p-4 sm:flex-row sm:items-center sm:justify-between"><h3 className="text-sm font-semibold text-[#edf3ef]">Daftar siswa <span className="ml-1 font-mono text-xs text-[#c1cdc8]">{loading ? '…' : rows.length}</span></h3><label className="w-full sm:max-w-[280px]"><span className="sr-only">Cari nama, NISN, nomor peserta, atau kelas</span><input className={inputClass} value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Cari siswa…" /></label></div>
        {loading ? <p className="p-5 text-sm text-[#c1cdc8]" role="status">Memuat daftar siswa…</p> : error && rows.length === 0 ? <div className="p-5"><p className="text-sm text-[#ffe2df]">Daftar siswa gagal dimuat.</p><button className={`${secondaryButton} mt-3`} onClick={load}>Coba lagi</button></div> : rows.length === 0 ? <div className="p-6"><p className="text-sm font-medium text-[#e1eae5]">Belum ada siswa</p><p className="mt-1 text-sm text-[#bdc9c4]">Tambah data siswa atau impor daftar dari CSV/XLSX.</p><button className={`${primaryButton} mt-4`} onClick={() => document.getElementById('student-name')?.focus()}>Tambah siswa pertama</button></div> : <div className="overflow-x-auto"><table className="w-full min-w-[620px] text-left text-sm"><thead className="border-b border-[#71817b] text-xs text-[#c1cdc8]"><tr><th className="px-4 py-3 font-medium">Nama</th><th className="px-4 py-3 font-medium">NISN</th><th className="px-4 py-3 font-medium">No. peserta</th><th className="px-4 py-3 font-medium">Kelas</th><th className="px-4 py-3 font-medium">Tindakan</th></tr></thead><tbody>{rows.map((student) => <tr className="border-b border-[#71817b] last:border-0" key={student.id}><td className="px-4 py-3 font-medium text-[#edf3ef]">{student.fullName}</td><td className="px-4 py-3 text-[#d1dcd7]">{student.nisn || '—'}</td><td className="px-4 py-3 text-[#d1dcd7]">{student.participantNumber || '—'}</td><td className="px-4 py-3 text-[#d1dcd7]">{student.className || '—'}</td><td className="px-4 py-3"><div className="flex gap-2"><button className={`${secondaryButton} !min-h-11 !px-2.5 !text-xs`} onClick={() => edit(student)}>Ubah</button><button className={`${secondaryButton} !min-h-11 !px-2.5 !text-xs`} onClick={() => remove(student)}>Hapus</button></div></td></tr>)}</tbody></table></div>}
      </div>
      <form className="h-fit border border-[#71817b] bg-[#151e20] p-5" onSubmit={submit}><div className="mb-4 border-b border-[#71817b] pb-3"><h3 className="text-sm font-semibold text-[#edf3ef]">{editing ? 'Ubah data siswa' : 'Tambah siswa'}</h3><p className="mt-1 text-xs text-[#bdc9c4]">Nama wajib diisi. Identifier bersifat opsional.</p></div><div className="space-y-4"><label className="block text-xs font-medium text-[#dce5e0]">Nama lengkap<input id="student-name" className={`${inputClass} mt-1.5`} required maxLength={160} value={form.fullName} onChange={(event) => setForm({ ...form, fullName: event.target.value })} /></label><label className="block text-xs font-medium text-[#dce5e0]">NISN <span className="font-normal text-[#bdc9c4]">(opsional)</span><input className={`${inputClass} mt-1.5`} inputMode="numeric" maxLength={30} value={form.nisn} onChange={(event) => setForm({ ...form, nisn: event.target.value })} /></label><label className="block text-xs font-medium text-[#dce5e0]">Nomor peserta <span className="font-normal text-[#bdc9c4]">(opsional)</span><input className={`${inputClass} mt-1.5`} maxLength={60} value={form.participantNumber} onChange={(event) => setForm({ ...form, participantNumber: event.target.value })} /></label><label className="block text-xs font-medium text-[#dce5e0]">Kelas<input className={`${inputClass} mt-1.5`} maxLength={60} value={form.className} onChange={(event) => setForm({ ...form, className: event.target.value })} /></label></div><div className="mt-5 flex flex-wrap gap-2"><button className={primaryButton} disabled={saving}>{saving ? 'Menyimpan…' : editing ? 'Simpan perubahan' : 'Simpan siswa'}</button>{editing && <button className={secondaryButton} type="button" onClick={clearForm}>Batal</button>}</div></form>
    </div>
    <p className="mt-4 text-xs leading-5 text-[#bdc9c4]">Impor mendukung file maksimal 20 MiB dan 10.000 baris. Header wajib berisi Nama atau Full Name; header NISN, No Peserta, dan Kelas opsional.</p>
  </section>
}

function ExamsPage() {
  const [rows, setRows] = useState<Exam[]>([])
  const [templates, setTemplates] = useState<Template[]>([])
  const [loading, setLoading] = useState(true)
  const [query, setQuery] = useState('')
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [editing, setEditing] = useState<Exam | null>(null)
  const [saving, setSaving] = useState(false)
  const [reload, setReload] = useState(0)
  const blank: ExamInput = { name: '', subject: '', className: '', examDate: '', templateId: 0, status: 'draft', notes: '' }
  const [form, setForm] = useState<ExamInput>(blank)
  const load = () => { setLoading(true); setError(''); Promise.all([Management.ListExams(query), Management.ListTemplates()]).then(([exams, availableTemplates]) => { setRows(exams ?? []); setTemplates(availableTemplates ?? []) }).catch((err: Error) => setError(err.message || 'Data ujian gagal dimuat.')).finally(() => setLoading(false)) }
  useEffect(() => { load() }, [query, reload])
  const reset = () => { setEditing(null); setForm(blank) }
  const submit = async (event: FormEvent) => { event.preventDefault(); setSaving(true); setError(''); setMessage(''); try { const input = { ...form, templateId: Number(form.templateId) || 0 }; if (editing) await Management.UpdateExam(editing.id, input); else await Management.CreateExam(input); reset(); setMessage(editing ? 'Ujian diperbarui.' : 'Ujian ditambahkan.'); setReload((value) => value + 1) } catch (err) { setError((err as Error).message || 'Ujian gagal disimpan.') } finally { setSaving(false) } }
  const edit = (exam: Exam) => { setEditing(exam); setForm({ name: exam.name, subject: exam.subject, className: exam.className, examDate: exam.examDate, templateId: exam.templateId, status: exam.status, notes: exam.notes }) }
  const remove = async (exam: Exam) => { if (!window.confirm(`Hapus ujian ${exam.name}? Ujian dengan riwayat scan tidak bisa dihapus.`)) return; setError(''); try { await Management.DeleteExam(exam.id); setMessage('Ujian dihapus.'); setReload((value) => value + 1) } catch (err) { setError((err as Error).message || 'Ujian gagal dihapus.') } }
  return <section className="management-page mx-auto max-w-[1320px] px-4 py-7 md:px-9 md:py-9"><PageHeading kicker="PENGELOLAAN · 02" title="Manajemen ujian" description="Catat mata pelajaran, kelas, tanggal, dan versi template yang dipakai. Kebijakan bobot nilai belum ditentukan." />
    {error && <p role="alert" className="mb-4 border border-[#e2a29b] bg-[#351f1d] p-3 text-sm text-[#ffe2df]">{error}</p>}{message && <p role="status" className="mb-4 border border-[#9edbb2] bg-[#1d3028] p-3 text-sm text-[#e1f5e7]">{message}</p>}
    <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_340px]"><div className="min-w-0 border border-[#71817b] bg-[#151e20]"><div className="flex flex-col gap-3 border-b border-[#71817b] p-4 sm:flex-row sm:items-center sm:justify-between"><h3 className="text-sm font-semibold text-[#edf3ef]">Daftar ujian <span className="ml-1 font-mono text-xs text-[#c1cdc8]">{loading ? '…' : rows.length}</span></h3><label className="w-full sm:max-w-[280px]"><span className="sr-only">Cari nama ujian, mata pelajaran, atau kelas</span><input className={inputClass} value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Cari ujian…" /></label></div>{loading ? <p className="p-5 text-sm text-[#c1cdc8]" role="status">Memuat daftar ujian…</p> : error && rows.length === 0 ? <div className="p-5"><p className="text-sm text-[#ffe2df]">Daftar ujian gagal dimuat.</p><button className={`${secondaryButton} mt-3`} onClick={load}>Coba lagi</button></div> : rows.length === 0 ? <div className="p-6"><p className="text-sm font-medium text-[#e1eae5]">Belum ada ujian</p><p className="mt-1 text-sm text-[#bdc9c4]">Buat ujian untuk menambahkan kunci jawaban dan memulai sesi scan.</p></div> : <div className="overflow-x-auto"><table className="w-full min-w-[640px] text-left text-sm"><thead className="border-b border-[#71817b] text-xs text-[#c1cdc8]"><tr><th className="px-4 py-3 font-medium">Ujian</th><th className="px-4 py-3 font-medium">Kelas</th><th className="px-4 py-3 font-medium">Tanggal</th><th className="px-4 py-3 font-medium">Status</th><th className="px-4 py-3 font-medium">Tindakan</th></tr></thead><tbody>{rows.map((exam) => <tr className="border-b border-[#71817b] last:border-0" key={exam.id}><td className="px-4 py-3"><span className="block font-medium text-[#edf3ef]">{exam.name}</span><span className="mt-0.5 block text-xs text-[#bdc9c4]">{exam.subject}</span></td><td className="px-4 py-3 text-[#d1dcd7]">{exam.className || '—'}</td><td className="px-4 py-3 text-[#d1dcd7]">{exam.examDate || '—'}</td><td className="px-4 py-3"><span className="border border-[#71817b] px-2 py-1 text-xs text-[#e1eae5]">{exam.status === 'draft' ? 'Draf' : exam.status === 'active' ? 'Aktif' : 'Ditutup'}</span></td><td className="px-4 py-3"><div className="flex gap-2"><button className={`${secondaryButton} !min-h-11 !px-2.5 !text-xs`} onClick={() => edit(exam)}>Ubah</button><button className={`${secondaryButton} !min-h-11 !px-2.5 !text-xs`} onClick={() => remove(exam)}>Hapus</button></div></td></tr>)}</tbody></table></div>}</div>
      <form className="h-fit border border-[#71817b] bg-[#151e20] p-5" onSubmit={submit}><div className="mb-4 border-b border-[#71817b] pb-3"><h3 className="text-sm font-semibold text-[#edf3ef]">{editing ? 'Ubah ujian' : 'Tambah ujian'}</h3><p className="mt-1 text-xs text-[#bdc9c4]">Nama ujian dan mata pelajaran wajib.</p></div><div className="space-y-3.5"><label className="block text-xs font-medium text-[#dce5e0]">Nama ujian<input className={`${inputClass} mt-1.5`} required maxLength={160} value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} /></label><label className="block text-xs font-medium text-[#dce5e0]">Mata pelajaran<input className={`${inputClass} mt-1.5`} required maxLength={120} value={form.subject} onChange={(event) => setForm({ ...form, subject: event.target.value })} /></label><label className="block text-xs font-medium text-[#dce5e0]">Kelas<input className={`${inputClass} mt-1.5`} maxLength={60} value={form.className} onChange={(event) => setForm({ ...form, className: event.target.value })} /></label><label className="block text-xs font-medium text-[#dce5e0]">Tanggal ujian<input className={`${inputClass} mt-1.5`} type="date" value={form.examDate} onChange={(event) => setForm({ ...form, examDate: event.target.value })} /></label><label className="block text-xs font-medium text-[#dce5e0]">Template<select className={`${inputClass} mt-1.5`} value={form.templateId} onChange={(event) => setForm({ ...form, templateId: Number(event.target.value) })}><option value={0}>Belum dipilih</option>{templates.map((template) => <option value={template.id} key={template.id}>{template.name} · v{template.version}</option>)}</select></label><label className="block text-xs font-medium text-[#dce5e0]">Status<select className={`${inputClass} mt-1.5`} value={form.status} onChange={(event) => setForm({ ...form, status: event.target.value })}><option value="draft">Draf</option><option value="active">Aktif</option><option value="closed">Ditutup</option></select></label><label className="block text-xs font-medium text-[#dce5e0]">Catatan<textarea className={`${inputClass} mt-1.5 min-h-20 resize-y`} maxLength={1000} value={form.notes} onChange={(event) => setForm({ ...form, notes: event.target.value })} /></label></div><div className="mt-5 flex flex-wrap gap-2"><button className={primaryButton} disabled={saving}>{saving ? 'Menyimpan…' : editing ? 'Simpan perubahan' : 'Simpan ujian'}</button>{editing && <button className={secondaryButton} type="button" onClick={reset}>Batal</button>}</div></form>
    </div></section>
}

function AnswerKeysPage() {
  const [exams, setExams] = useState<Exam[]>([])
  const [examId, setExamId] = useState(0)
  const [key, setKey] = useState<AnswerKey | null>(null)
  const [items, setItems] = useState<ItemInput[]>([])
  const [expected, setExpected] = useState(0)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [importing, setImporting] = useState(false)
  const [downloadingTemplate, setDownloadingTemplate] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  useEffect(() => { Management.ListExams('').then((rows) => { const list = rows ?? []; setExams(list); if (list.length) setExamId(list[0].id) }).catch((err: Error) => setError(err.message || 'Daftar ujian gagal dimuat.')).finally(() => setLoading(false)) }, [])
  useEffect(() => { if (!examId) { setKey(null); setItems([]); return } setLoading(true); setError(''); Management.GetAnswerKey(examId).then((value) => { setKey(value); setItems(hydrateAnswerItems(value.items)); setExpected(value.expectedItemCount) }).catch((err: Error) => { setKey(null); setItems([]); setExpected(0); if (!err.message.toLowerCase().includes('not found')) setError(err.message || 'Kunci jawaban gagal dimuat.') }).finally(() => setLoading(false)) }, [examId])
  const addItem = () => setItems([...items, { sectionCode: 'A', questionNumber: 1, subquestionNumber: 0, questionType: 'single', correctAnswers: ['A'], targetChoiceCount: 0 }])
  const updateItem = (index: number, patch: Partial<ItemInput>) => setItems(items.map((item, itemIndex) => itemIndex === index ? { ...item, ...patch } : item))
  const setCategoryStatementCount = (index: number, count: number) => setItems((current) => {
    const selected = current[index]
    if (!selected || selected.sectionCode !== 'C') return current
    const matching = current.filter((item) => item.sectionCode === 'C' && item.questionNumber === selected.questionNumber)
    const byStatement = new Map(matching.map((item) => [item.subquestionNumber, item]))
    const replacement = Array.from({ length: count }, (_, statementIndex) => byStatement.get(statementIndex + 1) ?? {
      sectionCode: 'C' as const, questionNumber: selected.questionNumber, subquestionNumber: statementIndex + 1,
      questionType: 'category', correctAnswers: [], targetChoiceCount: 0,
    })
    const firstIndex = current.findIndex((item) => item.sectionCode === 'C' && item.questionNumber === selected.questionNumber)
    const next = current.filter((item) => item.sectionCode !== 'C' || item.questionNumber !== selected.questionNumber)
    next.splice(firstIndex, 0, ...replacement)
    return next
  })
  const missingCategory = items.some((item) => item.sectionCode === 'C' && !categoryChoices(item.questionNumber).includes(item.correctAnswers?.[0] ?? ''))
  const missingMCMAChoiceCount = items.some((item) => item.sectionCode === 'B' && (item.targetChoiceCount < 1 || item.targetChoiceCount > 5 || (item.correctAnswers?.length ?? 0) !== item.targetChoiceCount))
  const save = async () => { setSaving(true); setError(''); setMessage(''); try { const result = await Management.SaveAnswerKey(examId, Number(expected) || 0, items); setKey(result); setItems(hydrateAnswerItems(result.items)); setMessage(`Kunci jawaban versi ${result.version} tersimpan.`) } catch (err) { setError((err as Error).message || 'Kunci jawaban gagal disimpan.') } finally { setSaving(false) } }
  const downloadTemplate = async () => {
    if (!examId || downloadingTemplate) return
    setDownloadingTemplate(true); setError(''); setMessage('')
    try {
      const file = await Management.DownloadAnswerKeyTemplate(examId)
      const binary = window.atob(file.dataBase64)
      const bytes = Uint8Array.from(binary, (character) => character.charCodeAt(0))
      const url = URL.createObjectURL(new Blob([bytes], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }))
      const link = window.document.createElement('a'); link.href = url; link.download = file.fileName; link.click(); URL.revokeObjectURL(url)
      setMessage('Template Excel berhasil diunduh.')
    } catch (err) { setError((err as Error).message || 'Template Excel gagal dibuat.') }
    finally { setDownloadingTemplate(false) }
  }
  const importTemplate = async (file?: File) => {
    if (!file) return
    setError(''); setMessage('')
    if (!examId) { setError('Pilih ujian sebelum mengimpor kunci.'); return }
    if (!file.name.toLowerCase().endsWith('.xlsx')) { setError('Pilih file Excel berformat .xlsx.'); return }
    if (file.size > 12 * 1024 * 1024) { setError('Ukuran file Excel maksimal 12 MB.'); return }
    setImporting(true)
    try {
      const bytes = new Uint8Array(await file.arrayBuffer())
      let binary = ''
      for (let offset = 0; offset < bytes.length; offset += 32768) binary += String.fromCharCode(...bytes.subarray(offset, offset + 32768))
      const result = await Management.ImportAnswerKeyExcel({ examId, expectedItemCount: Number(expected) || 0, fileName: file.name, dataBase64: window.btoa(binary) })
      setKey(result); setItems(hydrateAnswerItems(result.items)); setExpected(result.expectedItemCount)
      setMessage(`Kunci jawaban berhasil diimpor dan disimpan sebagai versi ${result.version}.`)
    } catch (err) { setError((err as Error).message || 'File Excel gagal diimpor.') }
    finally { setImporting(false) }
  }
  const statusText = key ? (key.countMatches ? 'Jumlah sesuai' : key.expectedItemCount ? 'Jumlah item belum sesuai' : 'Jumlah belum diverifikasi') : ''
  return <section className="management-page mx-auto max-w-[1320px] px-4 py-7 md:px-9 md:py-9"><PageHeading kicker="PEMERIKSAAN · 03" title="Kunci jawaban" description="Simpan pilihan benar per jenis soal. Setiap penyimpanan membuat versi baru agar perubahan sebelumnya tetap tercatat." />
    {error && <p role="alert" className="mb-4 border border-[#e2a29b] bg-[#351f1d] p-3 text-sm text-[#ffe2df]">{error}</p>}{message && <p role="status" className="mb-4 border border-[#9edbb2] bg-[#1d3028] p-3 text-sm text-[#e1f5e7]">{message}</p>}
    {loading && exams.length === 0 ? <p className="border border-[#71817b] bg-[#151e20] p-5 text-sm text-[#c1cdc8]" role="status">Memuat ujian…</p> : exams.length === 0 ? <div className="border border-[#71817b] bg-[#151e20] p-6"><p className="text-sm font-medium text-[#e1eae5]">Belum ada ujian</p><p className="mt-1 text-sm text-[#bdc9c4]">Buat ujian terlebih dahulu sebelum mengisi kunci jawaban.</p></div> : <div className="space-y-5"><div className="grid gap-4 border border-[#71817b] bg-[#151e20] p-4 md:grid-cols-[minmax(0,1fr)_12rem]"><label className="block min-w-0 text-xs font-medium text-[#dce5e0]">Pilih ujian<select className={`${inputClass} mt-1.5`} value={examId} onChange={(event) => setExamId(Number(event.target.value))}>{exams.map((exam) => <option value={exam.id} key={exam.id}>{exam.name} · {exam.subject}</option>)}</select></label><label className="block text-xs font-medium text-[#dce5e0]">Jumlah item yang diharapkan <span className="font-normal text-[#bdc9c4]">(opsional)</span><input className={`${inputClass} mt-1.5`} type="number" min="0" value={expected} onChange={(event) => setExpected(Number(event.target.value))} /></label><div className="flex flex-wrap items-end gap-3 md:col-span-2"><button type="button" className={secondaryButton} onClick={() => void downloadTemplate()} disabled={downloadingTemplate || importing || loading}>{downloadingTemplate ? 'Menyiapkan template…' : 'Unduh template Excel'}</button><label className="block min-w-0 text-xs font-medium text-[#dce5e0]">Upload kunci Excel (.xlsx)<input className={`${inputClass} mt-1.5 block max-w-full cursor-pointer disabled:cursor-not-allowed file:mr-3 file:border-0 file:bg-[#b4ebc5] file:px-3 file:py-1.5 file:font-medium file:text-[#14251b] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[#c4f1d0]`} type="file" accept=".xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" aria-label="Pilih file template kunci jawaban Excel" disabled={importing || downloadingTemplate || loading} onChange={(event) => { const file = event.currentTarget.files?.[0]; event.currentTarget.value = ''; void importTemplate(file) }} /></label>{importing && <p role="status" className="text-xs text-[#c6efd1]">Memvalidasi dan menyimpan kunci Excel…</p>}</div></div>
      {key && <div className="flex flex-wrap gap-x-5 gap-y-2 border border-[#71817b] bg-[#1b2727] p-4 text-sm"><span className="text-[#e1eae5]">Versi tersimpan <strong className="font-mono">{key.version}</strong></span><span className="text-[#e1eae5]">Item <strong className="font-mono">{key.actualItemCount}</strong></span><span className={key.countMatches ? 'text-[#c6efd1]' : 'text-[#f4d39c]'}>{statusText}</span><p className="basis-full text-xs text-[#bdc9c4]">{key.coverageMessage}</p></div>}
      <div className="space-y-3">{items.map((item, index) => { const choices = item.sectionCode === 'C' ? categoryChoices(item.questionNumber) : []; const selectedCategory = item.correctAnswers?.[0] ?? ''; return <div className={`grid gap-3 border border-[#71817b] bg-[#151e20] p-4 sm:items-end ${item.sectionCode === 'B' ? 'sm:grid-cols-[110px_90px_minmax(0,1fr)_auto]' : 'sm:grid-cols-[110px_90px_110px_minmax(180px,1fr)_auto]'}`} key={`${index}-${item.sectionCode}-${item.questionNumber}`}><label className="text-xs font-medium text-[#dce5e0]">Bagian<select className={`${inputClass} mt-1.5`} value={item.sectionCode} onChange={(event) => { const section = event.target.value as ItemInput['sectionCode']; updateItem(index, { sectionCode: section, questionType: section === 'A' ? 'single' : section === 'B' ? 'mcma' : 'category', subquestionNumber: section === 'C' ? Math.max(1, item.subquestionNumber) : 0, correctAnswers: section === 'C' ? [] : section === 'B' ? [] : ['A'], targetChoiceCount: 0 }) }}><option value="A">A · PG</option><option value="B">B · MCMA</option><option value="C">C · Kategori</option></select></label><label className="text-xs font-medium text-[#dce5e0]">Nomor<input className={`${inputClass} mt-1.5`} type="number" min="1" value={item.questionNumber} onChange={(event) => updateItem(index, { questionNumber: Number(event.target.value), ...(item.sectionCode === 'C' ? { correctAnswers: [] } : {}) })} /></label>{item.sectionCode === 'C' && (item.subquestionNumber === 1 ? <label className="text-xs font-medium text-[#dce5e0]">Jumlah pernyataan<select className={`${inputClass} mt-1.5`} value={items.filter((entry) => entry.sectionCode === 'C' && entry.questionNumber === item.questionNumber).length} onChange={(event) => setCategoryStatementCount(index, Number(event.target.value))}>{[1, 2, 3, 4].map((count) => <option key={count} value={count}>{count} pernyataan</option>)}</select></label> : <div className="text-xs font-medium text-[#dce5e0]">Pernyataan {item.subquestionNumber}</div>)}{item.sectionCode === 'C' ? <fieldset className="min-w-0 text-xs font-medium text-[#dce5e0]"><legend>Pilih kategori benar</legend>{choices.length ? <div className="mt-1.5 flex flex-wrap gap-2">{choices.map((choice) => <label key={choice} className={`flex min-h-11 cursor-pointer items-center gap-2 border px-3 py-2 text-sm ${selectedCategory === choice ? 'border-[#9edbb2] bg-[#1d3028] text-[#e1f5e7]' : 'border-[#71817b] bg-[#101719] text-[#e1eae5]'}`}><input className="peer sr-only" type="radio" name={`category-${index}-${item.questionNumber}`} value={choice} checked={selectedCategory === choice} onChange={() => updateItem(index, { correctAnswers: [choice] })} /><span aria-hidden="true" className={`grid h-4 w-4 shrink-0 place-items-center border text-[10px] leading-none text-[#14251b] peer-focus-visible:outline peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-[#c4f1d0] ${selectedCategory === choice ? 'border-[#b4ebc5] bg-[#b4ebc5]' : 'border-[#71817b] bg-[#101719]'}`}>{selectedCategory === choice ? '✓' : ''}</span><span>{choice}</span></label>)}</div> : <p className="mt-1.5 text-xs text-[#f1ddb9]">Nomor tidak tersedia pada template kategori.</p>}{!selectedCategory && choices.length > 0 && <p className="mt-1 text-xs font-normal text-[#f1ddb9]">Pilih salah satu kategori.</p>}</fieldset>  : item.sectionCode === 'B' ? <fieldset className="grid min-w-0 gap-x-5 gap-y-3 text-xs font-medium text-[#dce5e0] sm:grid-cols-[minmax(150px,0.6fr)_minmax(0,1.4fr)] sm:items-end"><div><legend>Jumlah jawaban benar</legend><select className={`${inputClass} mt-1.5`} value={item.targetChoiceCount} onChange={(event) => updateItem(index, { targetChoiceCount: Number(event.target.value) })}><option value={0}>Tentukan jumlah pilihan</option>{[1, 2, 3, 4, 5].map((count) => <option key={count} value={count}>{count} pilihan</option>)}</select><p className={`mt-2 text-xs font-normal ${(item.correctAnswers?.length ?? 0) === item.targetChoiceCount && item.targetChoiceCount > 0 ? 'text-[#c6efd1]' : 'text-[#f1ddb9]'}`}>{item.targetChoiceCount ? `${item.correctAnswers?.length ?? 0} dari ${item.targetChoiceCount} pilihan dicentang` : 'Tentukan jumlah jawaban benar terlebih dahulu.'}</p></div><div className="min-w-0"><p>Centang opsi yang benar</p><div className="mt-1.5 flex flex-wrap gap-2">{'ABCDE'.split('').map((choice) => { const checked = (item.correctAnswers ?? []).includes(choice); const limitReached = item.targetChoiceCount > 0 && (item.correctAnswers?.length ?? 0) >= item.targetChoiceCount; return <label key={choice} className={`flex min-h-11 cursor-pointer items-center gap-2 border px-3 py-2 text-sm ${checked ? 'border-[#9edbb2] bg-[#1d3028] text-[#e1f5e7]' : 'border-[#71817b] bg-[#101719] text-[#e1eae5]'}`}><input className="h-4 w-4 accent-[#b4ebc5]" type="checkbox" checked={checked} disabled={!item.targetChoiceCount || (!checked && limitReached)} onChange={(event) => { const current = item.correctAnswers ?? []; const next = event.target.checked ? [...current, choice] : current.filter((answer) => answer !== choice); updateItem(index, { correctAnswers: next }) }} /><span>{choice}</span></label>})}</div></div></fieldset> : <label className="text-xs font-medium text-[#dce5e0]">Pilihan benar<input className={`${inputClass} mt-1.5`} value={(item.correctAnswers ?? []).join(', ')} onChange={(event) => updateItem(index, { correctAnswers: event.target.value.split(',').map((value) => value.trim()).filter(Boolean) })} placeholder="A" /></label>}<button type="button" className={`${secondaryButton} !min-h-11`} onClick={() => setItems(items.filter((_, itemIndex) => itemIndex !== index))}>Hapus item</button></div>})}</div>
      <div className="flex flex-wrap gap-2"><button type="button" className={secondaryButton} onClick={addItem}>Tambah item kunci</button><button type="button" className={primaryButton} disabled={saving || loading || items.length === 0 || missingCategory || missingMCMAChoiceCount} onClick={save}>{saving ? 'Menyimpan…' : 'Simpan versi kunci'}</button></div><p className="text-xs leading-5 text-[#bdc9c4]">Bagian A memakai satu pilihan A–E. Bagian B menentukan jumlah jawaban benar, lalu centang opsi A–E sesuai jumlah itu. Bagian C memakai satu kategori sesuai label template. Penilaian dan kelengkapan terhadap template belum diterapkan.</p></div>}
  </section>
}

function ScanPage() {
  const [exams, setExams] = useState<Exam[]>([])
  const [students, setStudents] = useState<Student[]>([])
  const [selectedStudentID, setSelectedStudentID] = useState(() => Number(window.localStorage.getItem('mga-omr-scan-student-id')) || 0)
  const [template, setTemplate] = useState<Definition | null>(null)
  const [scanners, setScanners] = useState<Device[]>([])
  const [examID, setExamID] = useState(() => Number(window.localStorage.getItem('mga-omr-scan-exam-id')) || 0)
  const [deviceID, setDeviceID] = useState('')
  const [source, setSource] = useState<'scanner' | 'upload'>('scanner')
  const [resolution, setResolution] = useState(300)
  const [paperSize, setPaperSize] = useState('auto')
  const [orientation, setOrientation] = useState<'auto' | 'portrait' | 'landscape'>('auto')
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [scanning, setScanning] = useState(false)
  const [scanBatchCount, setScanBatchCount] = useState(() => {
    const exam = Number(window.localStorage.getItem('mga-omr-scan-exam-id')) || 0
    try { const saved = JSON.parse(window.localStorage.getItem(`mga-omr-active-scanner-batch-${exam}`) || 'null'); return Number(saved?.totalPages) >= 1 && Number(saved?.totalPages) <= 30 ? Number(saved.totalPages) : 1 } catch { return 1 }
  })
  const [scannerProgress, setScannerProgress] = useState(() => {
    const exam = Number(window.localStorage.getItem('mga-omr-scan-exam-id')) || 0
    try {
      const saved = JSON.parse(window.localStorage.getItem(`mga-omr-active-scanner-batch-${exam}`) || 'null')
      return saved ? `${saved.completedPages?.length ?? 0} dari ${saved.totalPages} lembar tersimpan; sesi siap dilanjutkan.` : ''
    } catch { return '' }
  })
  const [error, setError] = useState('')
  const [result, setResult] = useState<Awaited<ReturnType<typeof Management.ScanSheet>> | null>(null)
  const [gradingBusy, setGradingBusy] = useState(false)
  const [scanHistory, setScanHistory] = useState<NonNullable<Awaited<ReturnType<typeof Management.ListScannedSheets>>>>([])
  const [historyLoading, setHistoryLoading] = useState(false)
  const [historyError, setHistoryError] = useState('')
  const [historyDeleting, setHistoryDeleting] = useState(false)
  const [uploadFile, setUploadFile] = useState<File | null>(null)
  const [uploadPreview, setUploadPreview] = useState('')
  const [uploadSectionImages, setUploadSectionImages] = useState<SectionImage[]>([])
  const [sectionPreviewLoading, setSectionPreviewLoading] = useState(false)
  const [sectionPreviewError, setSectionPreviewError] = useState('')
  const [uploadPDF, setUploadPDF] = useState<PDFDocumentProxy | null>(null)
  const [uploadBusy, setUploadBusy] = useState(false)
  const [uploadReading, setUploadReading] = useState(false)
  const [uploadProgress, setUploadProgress] = useState('')
  const [uploadStatus, setUploadStatus] = useState('')
  const [uploadProgressPercent, setUploadProgressPercent] = useState<number | null>(null)
  const [uploadCandidateName, setUploadCandidateName] = useState('')
  const [uploadCompletedPages, setUploadCompletedPages] = useState<number[]>([])
  const [uploadError, setUploadError] = useState('')
  const [uploadNotice, setUploadNotice] = useState('')
  const uploadInput = useRef<HTMLInputElement>(null)

  const refresh = async () => {
    setRefreshing(true)
    setError('')
    try {
      const [examRows, devices, studentRows] = await Promise.all([Management.ListExams(''), Management.ListScanners(), Management.ListStudents('')])
      const availableExams = examRows ?? []
      const availableScanners = devices ?? []
      setStudents(studentRows ?? [])
      setSelectedStudentID((current) => { const available = studentRows ?? []; const preferred = Number(window.localStorage.getItem('mga-omr-scan-student-id')) || 0; const selected = available.some((student) => student.id === current) ? current : available.some((student) => student.id === preferred) ? preferred : 0; window.localStorage.setItem('mga-omr-scan-student-id', String(selected)); return selected })
      setExams(availableExams)
      setScanners(availableScanners)
      setExamID((current) => { const preferred = Number(window.localStorage.getItem('mga-omr-scan-exam-id')) || 0; const selected = availableExams.some((exam) => exam.id === current) ? current : availableExams.some((exam) => exam.id === preferred) ? preferred : (availableExams[0]?.id ?? 0); window.localStorage.setItem('mga-omr-scan-exam-id', String(selected)); return selected })
      setDeviceID((current) => availableScanners.some((device) => device.id === current) ? current : (availableScanners[0]?.id ?? ''))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Daftar scanner atau ujian gagal dimuat.')
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }

  useEffect(() => { void refresh() }, [])

  useEffect(() => {
    if (!examID) { setTemplate(null); return }
    let active = true
    Management.GetExamTemplateDefinition(examID).then((definition) => { if (active) setTemplate(definition) }).catch(() => { if (active) setTemplate(null) })
    return () => { active = false }
  }, [examID])

  useEffect(() => {
    if (!uploadPreview || !template) { setUploadSectionImages([]); setSectionPreviewError(''); setSectionPreviewLoading(false); return }
    let active = true
    setSectionPreviewLoading(true)
    setSectionPreviewError('')
    sliceAnswerSections(uploadPreview, template)
      .then((images) => { if (active) setUploadSectionImages(images) })
      .catch((cause) => { if (active) setSectionPreviewError(cause instanceof Error ? cause.message : 'Crop bagian jawaban gagal dibuat.') })
      .finally(() => { if (active) setSectionPreviewLoading(false) })
    return () => { active = false }
  }, [uploadPreview, template])

  useEffect(() => {
    if (!examID) { setScanHistory([]); setResult(null); return }
    let active = true
    setHistoryLoading(true)
    setHistoryError('')
    Management.ListScannedSheets(examID).then(async (rows) => {
      if (!active) return
      const history = rows ?? []
      setScanHistory(history)
      const storedSheetID = Number(window.localStorage.getItem(`mga-omr-last-sheet-${examID}`))
      const selected = history.find((item) => item.sheetId === storedSheetID) ?? history[0]
      if (!selected) { setResult(null); return }
      try {
        const storedResult = await Management.GetScannedSheet(selected.sheetId)
        if (active) setResult(storedResult)
      } catch (cause) {
        if (active) { setResult(null); setHistoryError(cause instanceof Error ? cause.message : 'Hasil scan tersimpan gagal dibuka.') }
      }
    }).catch((cause: Error) => { if (active) setHistoryError(cause.message || 'Riwayat scan gagal dimuat.') }).finally(() => { if (active) setHistoryLoading(false) })
    return () => { active = false }
  }, [examID])

  const showStoredResult = async (sheetID: number) => {
    setHistoryLoading(true)
    setHistoryError('')
    try {
      const storedResult = await Management.GetScannedSheet(sheetID)
      setResult(storedResult)
      window.localStorage.setItem(`mga-omr-last-sheet-${examID}`, String(sheetID))
    } catch (cause) {
      setHistoryError(cause instanceof Error ? cause.message : 'Hasil scan tersimpan gagal dibuka.')
    } finally {
      setHistoryLoading(false)
    }
  }

  const deleteScanHistory = async () => {
    if (!examID || historyDeleting || scanHistory.length === 0) return
    const examName = exams.find((exam) => exam.id === examID)?.name ?? 'ujian ini'
    if (!window.confirm(`Hapus semua riwayat scan untuk ${examName}? File scan, hasil pembacaan, dan nilai akan dihapus permanen. Data ujian dan kunci jawaban tetap tersimpan.`)) return
    setHistoryDeleting(true)
    setHistoryError('')
    try {
      await Management.DeleteScanHistory(examID)
      window.localStorage.removeItem(`mga-omr-last-sheet-${examID}`)
      setScanHistory([])
      setResult(null)
    } catch (cause) {
      setHistoryError(cause instanceof Error ? cause.message : 'Riwayat scan gagal dihapus.')
    } finally {
      setHistoryDeleting(false)
    }
  }

  const startScan = async () => {
    if (!examID || !selectedStudentID || !deviceID || scanning) return
    setScanning(true)
    setError('')
    setResult(null)
    const storageKey = `mga-omr-active-scanner-batch-${examID}`
    let completed = new Set<number>()
    try {
      let saved: { batchKey: string; deviceId: string; totalPages: number; sessionId: number } | null = null
      try { saved = JSON.parse(window.localStorage.getItem(storageKey) || 'null') } catch { saved = null }
      if (!saved || saved.deviceId !== deviceID || saved.totalPages !== scanBatchCount) {
        saved = { batchKey: `wia:${examID}:${deviceID}:${Date.now()}`, deviceId: deviceID, totalPages: scanBatchCount, sessionId: 0 }
      }
      const batch = await Management.PrepareScannedImageBatch(examID, saved.batchKey, `Scanner WIA · ${deviceID}`, scanBatchCount)
      await Management.SetScannedImageBatchStudent(batch.sessionId, selectedStudentID)
      completed = new Set(batch.completedPages ?? [])
      saved.sessionId = batch.sessionId
      window.localStorage.setItem(storageKey, JSON.stringify(saved))
      for (let pageNumber = 1; pageNumber <= scanBatchCount; pageNumber++) {
        if (completed.has(pageNumber)) continue
        setScannerProgress(`Memindai lembar ${pageNumber} dari ${scanBatchCount}. Ikuti dialog WIA.`)
        const scan = await Management.ScanSheet({ examId: examID, sessionId: batch.sessionId, pageNumber, deviceId: deviceID, resolution, orientation, paperSize })
        setResult(scan)
        window.localStorage.setItem(`mga-omr-last-sheet-${examID}`, String(scan.sheetId))
        completed.add(pageNumber)
        window.localStorage.setItem(storageKey, JSON.stringify({ ...saved, completedPages: [...completed] }))
        setScannerProgress(`${completed.size} dari ${scanBatchCount} lembar tersimpan.`)
      }
      window.localStorage.removeItem(storageKey)
      setScannerProgress(`${scanBatchCount} lembar dalam sesi scan selesai.`)
      setScanHistory((await Management.ListScannedSheets(examID)) ?? [])
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Pemindaian gagal. Periksa scanner dan driver WIA.')
      if (completed.size > 0) setScannerProgress(`${completed.size} dari ${scanBatchCount} lembar tersimpan. Mulai scan lagi untuk melanjutkan sesi.`)
    } finally {
      setScanning(false)
    }
  }

  const calculateGrade = async () => {
    if (!result || gradingBusy) return
    setGradingBusy(true)
    setHistoryError('')
    try {
      await Management.GradeScannedSheet(result.sheetId)
      setResult(await Management.GetScannedSheet(result.sheetId))
      setScanHistory((await Management.ListScannedSheets(examID)) ?? [])
    } catch (cause) {
      setHistoryError(cause instanceof Error ? cause.message : 'Penilaian gagal dihitung.')
    } finally {
      setGradingBusy(false)
    }
  }

  const selectUpload = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file) return
    setUploadCandidateName(file.name)
    setUploadStatus('Menyiapkan file...')
    setUploadProgressPercent(null)
    setUploadError('')
    setUploadNotice('')
    setUploadCompletedPages([])
    setUploadPreview('')
    setUploadPDF(null)
    setUploadFile(null)
    let preparedPageCount = 1
    if (file.size > 100 * 1024 * 1024) { setUploadStatus('File tidak dapat diproses.'); setUploadError('Ukuran file maksimal 100 MB.'); return }
    const extension = file.name.toLowerCase().split('.').pop()
    const isPDF = file.type === 'application/pdf' || extension === 'pdf'
    const isPNG = file.type === 'image/png' || extension === 'png'
    const isJPEG = file.type === 'image/jpeg' || ['jpg', 'jpeg'].includes(extension ?? '')
    setUploadReading(true)
    try {
      if (isPDF) {
        setUploadStatus('Membaca data PDF dari file...')
        const fileData = new Uint8Array(await file.arrayBuffer())
        setUploadStatus('Memuat mesin pembaca PDF...')
        const pdfjs = await import('pdfjs-dist')
        pdfjs.GlobalWorkerOptions.workerSrc = pdfWorkerUrl
        setUploadStatus('Menganalisis struktur PDF...')
        const loadingTask = pdfjs.getDocument({ data: fileData })
        loadingTask.onProgress = ({ loaded, total }) => { if (total > 0) setUploadProgressPercent(Math.round((loaded / total) * 100)) }
        const slowStatusTimer = window.setTimeout(() => setUploadStatus('PDF masih dianalisis. Dokumen scan yang besar atau padat dapat memerlukan waktu lebih lama...'), 8000)
        const pdf = await new Promise<PDFDocumentProxy>((resolve, reject) => {
          const timeout = window.setTimeout(() => {
            void loadingTask.destroy()
            reject(new Error('PDF belum selesai dibuka setelah 60 detik. Coba scan ulang atau unggah halaman sebagai JPG/PNG.'))
          }, 60_000)
          loadingTask.promise.then((document) => { window.clearTimeout(timeout); window.clearTimeout(slowStatusTimer); resolve(document) }, (cause) => { window.clearTimeout(timeout); window.clearTimeout(slowStatusTimer); reject(cause) })
        })
        if (pdf.numPages > 30) { setUploadStatus('PDF melebihi batas halaman.'); setUploadError('Satu antrean PDF dibatasi maksimal 30 halaman. Pisahkan dokumen menjadi beberapa file.'); return }
        preparedPageCount = pdf.numPages
        setUploadStatus(`Merender halaman 1 dari ${pdf.numPages} pada 600 DPI untuk preview...`)
        setUploadProgressPercent(null)
        const preview = await renderPDFPage(pdf, 1)
        setUploadPDF(pdf)
        setUploadPreview(preview)
      } else if (isPNG || isJPEG) {
        setUploadStatus('Membaca data gambar...')
        setUploadPreview(await new Promise<string>((resolve, reject) => {
          const reader = new FileReader()
          reader.onload = () => typeof reader.result === 'string' ? resolve(reader.result) : reject(new Error('Gambar gagal dibaca.'))
          reader.onerror = () => reject(new Error('Gambar gagal dibaca.'))
          reader.onprogress = (progress) => { if (progress.lengthComputable) setUploadProgressPercent(Math.round((progress.loaded / progress.total) * 100)) }
          reader.readAsDataURL(file)
        }))
      } else {
        setUploadStatus('Format file tidak didukung.')
        setUploadError('Pilih file PNG, JPG, JPEG, atau PDF.')
        return
      }
      if (examID > 0) {
        setUploadStatus('Memeriksa progres antrean yang tersimpan...')
        const batch = await Management.GetScannedImageBatch(examID, `${examID}:${file.name}:${file.size}:${file.lastModified}`, preparedPageCount)
        setUploadCompletedPages(batch.completedPages ?? [])
      }
      setUploadFile(file)
      setUploadStatus(`Preview siap · ${file.name}`)
      setUploadProgressPercent(100)
    } catch (cause) {
      setUploadStatus('Gagal membuka file.')
      setUploadError(cause instanceof Error ? cause.message : 'File gagal dibuka. Periksa kembali file scan.')
    } finally {
      setUploadReading(false)
    }
  }

  const importUpload = async () => {
    if (!uploadFile || !examID || !selectedStudentID || !template || uploadBusy) return
    setUploadBusy(true)
    setUploadError('')
    setUploadProgressPercent(null)
    setUploadNotice('')
    const pageCount = uploadPDF?.numPages ?? 1
    let completed = new Set(uploadCompletedPages)
    try {
      const batchKey = `${examID}:${uploadFile.name}:${uploadFile.size}:${uploadFile.lastModified}`
      const batch = await Management.PrepareScannedImageBatch(examID, batchKey, uploadFile.name, pageCount)
      await Management.SetScannedImageBatchStudent(batch.sessionId, selectedStudentID)
      completed = new Set(batch.completedPages ?? [])
      setUploadCompletedPages([...completed])
      for (let pageNumber = 1; pageNumber <= pageCount; pageNumber++) {
        if (completed.has(pageNumber)) continue
        setUploadProgress(`Memproses halaman ${pageNumber} dari ${pageCount}...`)
        if (uploadPDF && pageNumber > 1) { setUploadStatus(`Merender halaman ${pageNumber} dari ${pageCount} pada 600 DPI...`); setUploadProgressPercent(Math.round((completed.size / pageCount) * 100)) }
        const dataUrl = uploadPDF ? (pageNumber === 1 ? uploadPreview : await renderPDFPage(uploadPDF, pageNumber)) : uploadPreview
        const dataBase64 = dataUrl.slice(dataUrl.indexOf(',') + 1)
        setUploadStatus(`Menganalisis dan menyimpan halaman ${pageNumber} dari ${pageCount}...`)
        const fileExtension = uploadFile.name.toLowerCase().split('.').pop()
        const mimeType = uploadPDF ? 'image/jpeg' : uploadFile.type || (fileExtension === 'png' ? 'image/png' : 'image/jpeg')
        const scan = await Management.ImportScannedImage({ examId: examID, sessionId: batch.sessionId, fileName: uploadFile.name, mimeType, pageNumber, pageCount, dataBase64, paperSize, orientation })
        setResult(scan)
        window.localStorage.setItem(`mga-omr-last-sheet-${examID}`, String(scan.sheetId))
        completed.add(pageNumber)
        setUploadCompletedPages([...completed])
        setUploadProgressPercent(Math.round((completed.size / pageCount) * 100))
      }
      setUploadStatus('Impor selesai.')
      setScanHistory((await Management.ListScannedSheets(examID)) ?? [])
      setUploadNotice(`${pageCount} halaman tersimpan sebagai lembar scan.`)
    } catch (cause) {
      setUploadStatus('Impor gagal pada tahap pemrosesan.')
      setUploadError(cause instanceof Error ? cause.message : 'Unggahan gagal diproses.')
      if (completed.size > 0) setUploadNotice(`${completed.size} dari ${pageCount} halaman sudah tersimpan. Pilih kembali file yang sama untuk melanjutkan dari halaman yang belum selesai.`)
    } finally {
      setUploadBusy(false)
      setUploadProgress('')
    }
  }

  const qualityNotes = result?.qualityNotes ?? []

  return <section className="mx-auto max-w-[1320px] px-4 py-7 md:px-9 md:py-10" aria-labelledby="page-title">
    <PageHeading kicker="FASE 4 · TEMPLATE DAN PREPROCESSING" title="Scan lembar jawaban" description="Pilih sumber scan dari mesin atau file, gunakan ujian dengan template yang sesuai, lalu periksa hasil preprocessing." />
    {error && <div className="mb-5 flex flex-wrap items-center justify-between gap-3 border border-[#c68d72] bg-[#2a211e] px-4 py-3 text-sm text-[#ffe0d0]" role="alert"><p>{error}</p><button className={secondaryButton} onClick={() => void refresh()} disabled={refreshing}>{refreshing ? 'Memuat...' : 'Coba lagi'}</button></div>}
    <div className="grid gap-5 xl:grid-cols-[minmax(320px,0.82fr)_minmax(0,1.18fr)]">
      <div className="border border-[#71817b] bg-[#151e20]">
        <div className="border-b border-[#71817b] px-5 py-4"><p className="font-mono text-[10px] tracking-[0.14em] text-[#b4ebc5]">PENGATURAN PENGAMBILAN</p><h3 className="mt-1 text-base font-medium text-[#edf3ef]">Sumber dan kualitas scan</h3></div>
        <div className="space-y-4 p-5">
          <label className="block text-xs font-medium text-[#dce5e0]">Ujian<select className={`${inputClass} mt-1.5`} value={examID} onChange={(event) => { const selected = Number(event.target.value); setExamID(selected); window.localStorage.setItem('mga-omr-scan-exam-id', String(selected)) }} disabled={loading || exams.length === 0}><option value={0}>{loading ? 'Memuat ujian...' : exams.length ? 'Pilih ujian' : 'Belum ada ujian'}</option>{exams.map((exam) => <option key={exam.id} value={exam.id}>{exam.name} · {exam.subject} · {exam.className || 'Semua kelas'}</option>)}</select></label>
          <label className="block text-xs font-medium text-[#dce5e0]">Siswa yang jawabannya akan dipindai atau diunggah<select className={`${inputClass} mt-1.5`} value={selectedStudentID} onChange={(event) => { const selected = Number(event.target.value); setSelectedStudentID(selected); window.localStorage.setItem('mga-omr-scan-student-id', String(selected)) }} disabled={loading || scanning || uploadBusy || students.length === 0}><option value={0}>{loading ? 'Memuat daftar siswa...' : students.length ? 'Pilih siswa sebelum scan/upload' : 'Belum ada data siswa'}</option>{students.map((student) => <option key={student.id} value={student.id}>{student.fullName}{student.nisn ? ` · NISN ${student.nisn}` : ''}{student.participantNumber ? ` · Peserta ${student.participantNumber}` : ''}</option>)}</select><span className="mt-1.5 block text-[11px] leading-5 text-[#bac7c2]">Semua halaman dalam satu antrean akan ditautkan ke siswa ini. Pilihan tersimpan untuk melanjutkan antrean.</span></label>
          {!loading && students.length === 0 && <p className="border-l-2 border-[#e5bd80] bg-[#24231f] px-3 py-2.5 text-xs leading-5 text-[#f1ddb9]" role="status">Tambahkan data siswa terlebih dahulu sebelum memindai atau mengunggah jawaban.</p>}
          {examID > 0 && (template ? <div className="border border-[#71817b] bg-[#101719] px-3 py-3" role="status"><p className="text-xs font-medium text-[#e1eae5]">Template lembar</p><p className="mt-1 text-sm text-[#c6efd1]">{template.name} · {template.version} · {template.page.paperSize} {template.page.orientation}</p><p className="mt-1 text-[11px] text-[#bac7c2]">{template.page.width} × {template.page.height} pt · status {template.status}</p></div> : <p className="border-l-2 border-[#e5bd80] bg-[#24231f] px-3 py-2.5 text-xs leading-5 text-[#f1ddb9]" role="status">Ujian ini belum memiliki definisi template yang tersedia. Pilih template pada data ujian sebelum memindai.</p>)}
          <div className="grid gap-3 sm:grid-cols-2"><label className="block text-xs font-medium text-[#dce5e0]">Ukuran kertas scan<select className={`${inputClass} mt-1.5`} value={paperSize} onChange={(event) => setPaperSize(event.target.value)}><option value="auto">Otomatis (deteksi dari gambar)</option><option value="A5">A5</option><option value="A4">A4</option><option value="A3">A3</option><option value="F4">F4</option><option value="Letter">Letter</option><option value="Legal">Legal</option></select></label><label className="block text-xs font-medium text-[#dce5e0]">Orientasi template<select className={`${inputClass} mt-1.5`} value={orientation} onChange={(event) => setOrientation(event.target.value as 'auto' | 'portrait' | 'landscape')}><option value="auto">Otomatis (ikuti gambar/template)</option><option value="portrait">Portrait</option><option value="landscape">Landscape</option></select></label></div>
          <label className="block text-xs font-medium text-[#dce5e0]">Perangkat scanner<select className={`${inputClass} mt-1.5`} value={deviceID} onChange={(event) => setDeviceID(event.target.value)} disabled={loading || scanners.length === 0}><option value="">{loading ? 'Memeriksa perangkat...' : scanners.length ? 'Pilih scanner' : 'Tidak ada scanner WIA'}</option>{scanners.map((device) => <option key={device.id} value={device.id}>{device.name}</option>)}</select></label>
          <div className="grid gap-2 sm:grid-cols-2" role="group" aria-label="Pilih sumber scan">
            <button type="button" aria-pressed={source === 'scanner'} onClick={() => setSource('scanner')} className={`min-h-14 border px-4 py-3 text-left text-sm font-medium ${source === 'scanner' ? 'border-[#9edbb2] bg-[#1d3028] text-[#e1f5e7]' : 'border-[#71817b] bg-[#101719] text-[#dce5e0]'}`}><span className="block">Gunakan mesin scanner</span><span className="mt-1 block text-xs font-normal text-[#bac7c2]">Pindai langsung melalui WIA</span></button>
            <button type="button" aria-pressed={source === 'upload'} onClick={() => setSource('upload')} className={`min-h-14 border px-4 py-3 text-left text-sm font-medium ${source === 'upload' ? 'border-[#9edbb2] bg-[#1d3028] text-[#e1f5e7]' : 'border-[#71817b] bg-[#101719] text-[#dce5e0]'}`}><span className="block">Upload hasil scan</span><span className="mt-1 block text-xs font-normal text-[#bac7c2]">Pilih gambar atau PDF dari perangkat</span></button>
          </div>
          {source === 'scanner' && <>
          <label className="block text-xs font-medium text-[#dce5e0]">Perangkat scanner<select className={`${inputClass} mt-1.5`} value={deviceID} onChange={(event) => setDeviceID(event.target.value)} disabled={loading || scanners.length === 0}><option value="">{loading ? 'Memeriksa perangkat...' : scanners.length ? 'Pilih scanner' : 'Tidak ada scanner WIA'}</option>{scanners.map((device) => <option key={device.id} value={device.id}>{device.name}</option>)}</select></label>
          {scanners.length === 0 && !loading && !error && <p className="border-l-2 border-[#e5bd80] bg-[#24231f] px-3 py-2.5 text-xs leading-5 text-[#f1ddb9]" role="status">Windows Image Acquisition aktif, tetapi tidak ada scanner WIA yang terdaftar. Sambungkan perangkat dan pasang driver WIA, lalu muat ulang daftar.</p>}
          <label className="block text-xs font-medium text-[#dce5e0]">Resolusi<select className={`${inputClass} mt-1.5`} value={resolution} onChange={(event) => setResolution(Number(event.target.value))}><option value={300}>300 DPI · disarankan</option><option value={600}>600 DPI</option></select></label>
          <label className="block text-xs font-medium text-[#dce5e0]">Jumlah lembar dalam satu sesi (1–30)<input className={`${inputClass} mt-1.5 max-w-40`} type="number" min="1" max="30" value={scanBatchCount} disabled={scanning} onChange={(event) => setScanBatchCount(Math.max(1, Math.min(30, Number(event.target.value) || 1)))} /></label>
          <div className="flex items-center justify-between gap-3 border border-[#71817b] bg-[#101719] px-3 py-3"><div><p className="text-xs font-medium text-[#e1eae5]">Mode gambar</p><p className="mt-1 text-[11px] text-[#bac7c2]">Grayscale · PNG</p></div><span className="font-mono text-[10px] text-[#c6efd1]">WIA</span></div>
          <div className="flex flex-wrap gap-2 pt-1"><button className={primaryButton} onClick={() => void startScan()} disabled={loading || scanning || !examID || !selectedStudentID || !deviceID || !template}>{scanning ? scannerProgress || 'Memindai…' : scanBatchCount > 1 ? 'Mulai / lanjutkan sesi scan' : 'Mulai scan'}</button><button className={secondaryButton} onClick={() => void refresh()} disabled={loading || refreshing || scanning}>{refreshing ? 'Memuat…' : 'Muat ulang perangkat'}</button></div>
          {scannerProgress && <p className="text-xs leading-5 text-[#c6efd1]" role="status">{scannerProgress}</p>}
          <p className="text-xs leading-5 text-[#bac7c2]">Setiap halaman dipindai dan disimpan berurutan ke satu sesi. Jika proses terhenti, buka lagi sesi dengan jumlah lembar dan scanner yang sama untuk melanjutkan halaman yang belum tersimpan.</p>
          </>}
          {source === 'upload' && <div className="border-t border-[#71817b] pt-4">
            <p className="font-mono text-[10px] tracking-[0.14em] text-[#b4ebc5]">UNGGAH HASIL SCAN</p>
            <p className="mt-2 text-xs leading-5 text-[#bac7c2]">Impor gambar PNG/JPG atau PDF hingga 30 halaman. PDF dirender lokal hingga 600 DPI (maksimal 48 megapiksel per halaman), lalu dipotong mengikuti area PG single, PG campuran, dan Kompleks pada template. Gambar raster memakai resolusi aslinya.</p>
            {!template && <p className="mt-3 border-l-2 border-[#e5bd80] bg-[#24231f] px-3 py-2.5 text-xs leading-5 text-[#f1ddb9]" role="status">Pilih ujian dengan template terlebih dahulu. Kamu tetap bisa memilih file dan melihat preview, lalu impor setelah template tersedia.</p>}
            <label className="mt-3 block text-xs font-medium text-[#dce5e0]">File scan<input ref={uploadInput} className={`${inputClass} mt-1.5`} type="file" accept=".png,.jpg,.jpeg,.pdf,image/png,image/jpeg,application/pdf" onChange={(event) => void selectUpload(event)} disabled={uploadBusy || uploadReading || !selectedStudentID} /></label>
            {(uploadReading || uploadBusy || uploadStatus) && <div className="mt-3 border border-[#71817b] bg-[#101719] p-3" aria-live="polite"><p className="break-all text-xs font-medium text-[#e1eae5]">{uploadCandidateName}</p><p className="mt-1 text-xs text-[#c6efd1]">{uploadStatus || uploadProgress}</p>{(uploadReading || uploadBusy) && <div className="mt-2 h-2 overflow-hidden bg-[#263331]" role="progressbar" aria-label={uploadStatus || uploadProgress} aria-valuemin={0} aria-valuemax={100} aria-valuenow={uploadProgressPercent ?? undefined} aria-valuetext={uploadProgressPercent === null ? 'Sedang diproses' : `${uploadProgressPercent}%`}><div className={`h-full bg-[#b4ebc5] transition-[width] duration-300 ${uploadProgressPercent === null ? 'w-1/3 animate-pulse' : ''}`} style={uploadProgressPercent === null ? undefined : { width: `${uploadProgressPercent}%` }} /></div>}</div>}
            {uploadFile && uploadPreview && <div className="mt-3 border border-[#71817b] bg-[#101719] p-3"><p className="break-all text-xs font-medium text-[#e1eae5]">{uploadFile.name}{uploadPDF ? ` · ${uploadPDF.numPages} halaman PDF` : ''}</p><p className="mt-1 text-xs text-[#c6efd1]">Untuk siswa: {students.find((student) => student.id === selectedStudentID)?.fullName || 'Belum dipilih'}</p><img src={uploadPreview} alt="Preview halaman pertama file scan yang dipilih" className="mx-auto mt-3 max-h-52 max-w-full object-contain" /><div className="mt-4 border-t border-[#34413d] pt-3"><p className="text-xs font-medium text-[#e1eae5]">Potongan area jawaban · {uploadPDF ? 'PDF dirender hingga 600 DPI' : 'resolusi asli gambar'}</p><p className="mt-1 text-[11px] leading-5 text-[#bdc9c4]">Potongan dihitung dari batas area jawaban di template, dengan margin agar baris soal dan tanda tetap terlihat.</p>{sectionPreviewLoading && <p className="mt-2 text-xs text-[#c6efd1]" role="status">Membuat tiga potongan gambar…</p>}{sectionPreviewError && <p className="mt-2 text-xs text-[#ffe0d0]" role="alert">{sectionPreviewError}</p>}<div className="mt-3 space-y-3">{uploadSectionImages.map((section) => <figure key={section.section} className="border border-[#34413d] bg-[#151e20] p-2"><figcaption className="mb-2 flex items-center justify-between gap-2 text-xs font-medium text-[#dce5e0]"><span>{section.section} · {section.label}</span><span className="font-mono text-[10px] text-[#bdc9c4]">ZOOM</span></figcaption><img src={section.dataUrl} alt={`Potongan jawaban ${section.label}`} className="mx-auto max-h-[32vh] w-full object-contain" /></figure>)}</div></div><p className="mt-3 text-xs text-[#bdc9c4]" role="status">Progres tersimpan: {uploadCompletedPages.length} dari {uploadPDF?.numPages ?? 1} halaman.</p><button className={`${primaryButton} mt-3 w-full`} onClick={() => void importUpload()} disabled={uploadBusy || !examID || !selectedStudentID || !template || uploadCompletedPages.length >= (uploadPDF?.numPages ?? 1)}>{uploadBusy ? uploadProgress : uploadCompletedPages.length >= (uploadPDF?.numPages ?? 1) ? 'Semua halaman sudah diimpor' : uploadCompletedPages.length ? 'Lanjutkan antrean scan' : uploadPDF ? `Impor ${uploadPDF.numPages} halaman` : 'Impor lembar ini'}</button></div>}
            {uploadError && <p className="mt-3 border border-[#c68d72] bg-[#2a211e] px-3 py-2 text-xs leading-5 text-[#ffe0d0]" role="alert">{uploadError}</p>}
            {uploadNotice && <p className="mt-3 border border-[#71817b] bg-[#1b2727] px-3 py-2 text-xs leading-5 text-[#c6efd1]" role="status">{uploadNotice}</p>}
          </div>}
        </div>
      </div>
      <div className="border border-[#71817b] bg-[#151e20]">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#71817b] px-5 py-4"><div><p className="font-mono text-[10px] tracking-[0.14em] text-[#b4ebc5]">HASIL PENGAMBILAN</p><h3 className="mt-1 text-base font-medium text-[#edf3ef]">Preview lembar</h3></div><span className="border border-[#71817b] px-2 py-1 font-mono text-[10px] text-[#d4dfda]">{result ? 'TERSIMPAN' : scanning ? 'MEMINDAI' : 'MENUNGGU SCAN'}</span></div>
        {result ? <div className="p-4 sm:p-5">
          <p className="mb-3 border border-[#71817b] bg-[#101719] px-3 py-2 text-xs text-[#c6efd1]" role="status">Ukuran terdeteksi: {result.paperSize || template?.page.paperSize || 'Template'} · {result.pageOrientation || template?.page.orientation || 'orientasi template'}</p>
          <p className="mb-4 border border-[#71817b] bg-[#101719] px-3 py-2 text-xs text-[#c6efd1]" role="status">Siswa yang dipilih sebelum scan: {result.studentName || 'Belum ditautkan'}</p>
          {result.duplicateOfSheetId > 0 && <p className="mb-3 border border-[#e5bd80] bg-[#24231f] px-3 py-2 text-xs leading-5 text-[#f1ddb9]" role="status">Perhatian: isi gambar identik dengan lembar #{result.duplicateOfSheetId}. Periksa apakah scan ini memang duplikat sebelum menilainya.</p>}
          <div className="grid gap-4 lg:grid-cols-2">
            <figure><figcaption className="mb-2 text-xs font-medium text-[#dce5e0]">Scan asli · file sumber</figcaption><div className="grid min-h-[280px] place-items-center border border-[#71817b] bg-[#101719] p-3"><img src={result.preview} alt="Scan asli lembar jawaban" className="max-h-[60vh] max-w-full object-contain" /></div></figure>
            <figure><figcaption className="mb-2 text-xs font-medium text-[#dce5e0]">Threshold Otsu · nilai {result.threshold}</figcaption><div className="grid min-h-[280px] place-items-center border border-[#71817b] bg-[#101719] p-3"><img src={result.processedPreview} alt="Hasil threshold hitam putih untuk pemeriksaan awal" className="max-h-[60vh] max-w-full object-contain" /></div></figure>
            <figure className="lg:col-span-2"><figcaption className="mb-2 text-xs font-medium text-[#dce5e0]">Overlay area jawaban pada hasil Threshold Otsu · pemetaan berdasarkan ukuran template</figcaption><div className="grid min-h-[280px] place-items-center border border-[#71817b] bg-[#101719] p-3"><img src={result.overlayPreview} alt="Overlay 190 area jawaban pada gambar Threshold Otsu" className="max-h-[55vh] max-w-full object-contain" /></div></figure>
          </div>
          <p className="mt-3 text-xs leading-5 text-[#bac7c2]">Overlay memakai skala penuh halaman; kemiringan kecil dikoreksi otomatis. Deteksi batas kertas, perspektif, dan ketepatan area tetap perlu diverifikasi pada scan fisik.</p>
          <p className="mt-2 text-xs text-[#dce5e0]" role="status">{result.rotationApplied ? `Koreksi kemiringan diterapkan (${result.skewDegrees.toFixed(2)}°).` : 'Tidak ada koreksi kemiringan otomatis yang diterapkan.'}</p>
          {qualityNotes.length > 0 && <div className="mt-3 border-l-2 border-[#e5bd80] bg-[#24231f] px-3 py-2.5 text-xs leading-5 text-[#f1ddb9]" role="status"><p className="font-medium">Periksa kualitas scan</p><ul className="mt-1 list-inside list-disc">{qualityNotes.map((note, index) => <li key={`${index}-${note}`}>{note}</li>)}</ul></div>}
          {qualityNotes.length === 0 && <p className="mt-3 text-xs leading-5 text-[#bac7c2]" role="status">Tidak ada peringatan kualitas otomatis; tetap cocokkan overlay dengan kertas fisik.</p>}
          <OMRReadings answers={(result.answers ?? []).map((answer) => ({ ...answer, selectedAnswers: answer.selectedAnswers ?? [], options: answer.options ?? [] }))} />
          <ManualImageReader result={result} template={template} onSaved={(updated) => { setResult((current) => current ? { ...updated, preview: current.preview, grayscalePreview: current.grayscalePreview, processedPreview: current.processedPreview, overlayPreview: current.overlayPreview } : updated); void Management.ListScannedSheets(examID).then((rows) => setScanHistory(rows ?? [])) }} />
          <GradingSummary grading={result.grading} notice={result.gradingNotice} busy={gradingBusy} onCalculate={() => void calculateGrade()} />
          <dl className="mt-4 grid gap-3 text-xs sm:grid-cols-2"><div><dt className="text-[#aebcb6]">Sesi / lembar</dt><dd className="mt-1 font-mono text-[#e1eae5]">{result.sessionId} / {result.sheetId}</dd></div><div><dt className="text-[#aebcb6]">Hash SHA-256 file sumber</dt><dd className="mt-1 break-all font-mono text-[#e1eae5]">{result.sha256}</dd></div><div className="sm:col-span-2"><dt className="text-[#aebcb6]">Lokasi file</dt><dd className="mt-1 break-all font-mono text-[#e1eae5]">{result.path}</dd></div></dl>
        </div> : <div className="grid min-h-[360px] place-items-center p-6 text-center"><div className="max-w-sm"><p className="font-mono text-[10px] tracking-[0.14em] text-[#b4ebc5]">{scanning ? 'TRANSFER WIA BERJALAN' : 'BELUM ADA HASIL'}</p><p className="mt-3 text-sm leading-6 text-[#cbd6d1]">{scanning ? 'Ikuti dialog transfer scanner. Batalkan dari dialog tersebut jika ingin menghentikan pemindaian.' : 'Hasil scan akan tampil di sini setelah satu lembar berhasil dipindai.'}</p></div></div>}
      </div>
    </div>
    <section className="mt-5 border border-[#71817b] bg-[#151e20]" aria-labelledby="scan-history-heading">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#71817b] px-5 py-4"><div><p className="font-mono text-[10px] tracking-[0.14em] text-[#b4ebc5]">TERSIMPAN DI PERANGKAT</p><h3 id="scan-history-heading" className="mt-1 text-sm font-medium text-[#edf3ef]">Riwayat scan</h3><p className="mt-1 text-xs text-[#bdc9c4]">File gambar dan hasil scan memakai ruang penyimpanan lokal.</p></div><div className="flex items-center gap-3"><span className="font-mono text-[10px] text-[#bdc9c4]">{scanHistory.length} LEMBAR</span><button type="button" className={secondaryButton} onClick={() => void deleteScanHistory()} disabled={historyDeleting || historyLoading || scanning || uploadBusy || scanHistory.length === 0}>{historyDeleting ? 'Menghapus…' : 'Hapus semua riwayat'}</button></div></div>
      {historyError && <p className="border-b border-[#71817b] bg-[#2a211e] px-5 py-3 text-xs text-[#ffe0d0]" role="alert">{historyError}</p>}
      {historyLoading && <p className="px-5 py-4 text-xs text-[#c6efd1]" role="status">Memuat hasil scan tersimpan...</p>}
      {!historyLoading && scanHistory.length === 0 && <p className="px-5 py-4 text-xs leading-5 text-[#bdc9c4]">Belum ada hasil scan untuk ujian ini.</p>}
      {scanHistory.length > 0 && <ul className="divide-y divide-[#34413d]">{scanHistory.map((item) => <li key={item.sheetId}><button type="button" aria-pressed={result?.sheetId === item.sheetId} onClick={() => void showStoredResult(item.sheetId)} className={`flex min-h-14 w-full flex-wrap items-center justify-between gap-x-4 gap-y-1 px-5 py-3 text-left hover:bg-[#1b2727] ${result?.sheetId === item.sheetId ? 'bg-[#1d3028]' : ''}`}><span className="min-w-0 flex-1"><span className="block truncate text-xs font-medium text-[#e1eae5]">Lembar {item.sheetId} · {item.studentName || item.source || 'Scan tersimpan'}{item.duplicateOfSheetId ? ` · Duplikat #${item.duplicateOfSheetId}` : ''}</span><span className="mt-1 block text-[11px] text-[#bdc9c4]">{item.scannedAt} · {item.answerCount ? `${item.answerCount} jawaban · ${item.reviewCount} perlu verifikasi` : 'Hasil OMR belum tersedia'}</span></span><span className="font-mono text-[10px] text-[#c6efd1]">{item.status.toUpperCase()}</span></button></li>)}</ul>}
    </section>
  </section>
}



function VerificationPage() {
  type QueueItem = NonNullable<Awaited<ReturnType<typeof Management.ListVerificationQueue>>>[number]
  type ScanResult = Awaited<ReturnType<typeof Management.GetScannedSheet>>
  type Reading = NonNullable<ScanResult['answers']>[number]
  const [exams, setExams] = useState<Exam[]>([])
  const [examID, setExamID] = useState(0)
  const [queue, setQueue] = useState<QueueItem[]>([])
  const [selectedSheetID, setSelectedSheetID] = useState(0)
  const [scan, setScan] = useState<ScanResult | null>(null)
  const [activeKey, setActiveKey] = useState('')
  const [selectedAnswers, setSelectedAnswers] = useState<string[]>([])
  const [emptyChoiceSelected, setEmptyChoiceSelected] = useState(false)
  const [crops, setCrops] = useState<NonNullable<Awaited<ReturnType<typeof Management.GetAnswerCrops>>>>([])
  const [complexQuestionCrop, setComplexQuestionCrop] = useState('')
  const [actorName, setActorName] = useState(() => window.localStorage.getItem('mga-omr-verification-actor') ?? '')
  const [reason, setReason] = useState('')
  const [loading, setLoading] = useState(true)
  const [detailLoading, setDetailLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const activeAnswers = (scan?.answers ?? []).filter((answer) => answer.readingStatus === 'review')
  const activeAnswer = activeAnswers.find((answer) => `${answer.sectionCode}/${answer.questionNumber}/${answer.subquestionNumber}` === activeKey) ?? null
  const activeOptions = activeAnswer?.options ?? []
  const detectedAnswers = activeAnswer?.selectedAnswers ?? []

  useEffect(() => {
    let active = true
    Management.ListExams('').then((rows) => { if (active) setExams(rows ?? []) }).catch((cause: Error) => { if (active) setError(cause.message || 'Daftar ujian gagal dimuat.') }).finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [])

  const reloadQueue = async (id: number) => {
    setLoading(true)
    setError('')
    try { setQueue((await Management.ListVerificationQueue(id)) ?? []) }
    catch (cause) { setError(cause instanceof Error ? cause.message : 'Antrean verifikasi gagal dimuat.') }
    finally { setLoading(false) }
  }
  useEffect(() => { void reloadQueue(examID) }, [examID])

  const selectReading = (answer: Reading) => {
    setActiveKey(`${answer.sectionCode}/${answer.questionNumber}/${answer.subquestionNumber}`)
    const detected = answer.selectedAnswers ?? []
    setSelectedAnswers(answer.sectionCode === 'B' ? [...detected] : detected.length === 1 ? [...detected] : [])
    setEmptyChoiceSelected(false)
    setReason('')
    setError('')
  }

  const openSheet = async (item: QueueItem) => {
    setDetailLoading(true)
    setError('')
    setNotice('')
    try {
      const result = await Management.GetScannedSheet(item.sheetId)
      setSelectedSheetID(item.sheetId)
      setScan(result)
      const first = (result.answers ?? []).find((answer) => answer.readingStatus === 'review')
      if (first) selectReading(first)
      else { setActiveKey(''); setSelectedAnswers([]); setEmptyChoiceSelected(false) }
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Lembar scan gagal dibuka.') }
    finally { setDetailLoading(false) }
  }

  useEffect(() => {
    if (!scan || !activeAnswer) { setCrops([]); return }
    let active = true
    setCrops([])
    Management.GetAnswerCrops(scan.sheetId, activeAnswer.sectionCode, activeAnswer.questionNumber, activeAnswer.subquestionNumber)
      .then((rows) => { if (active) setCrops(rows ?? []) })
      .catch((cause: Error) => { if (active) setError(cause.message || 'Crop area jawaban gagal dimuat.') })
    return () => { active = false }
  }, [scan?.sheetId, activeKey])

  useEffect(() => {
    if (!scan || !activeAnswer || activeAnswer.sectionCode !== 'C') { setComplexQuestionCrop(''); return }
    let active = true
    setComplexQuestionCrop('')
    Management.GetComplexQuestionCrop(scan.sheetId, activeAnswer.questionNumber)
      .then((crop) => { if (active) setComplexQuestionCrop(crop) })
      .catch((cause: Error) => { if (active) setError(cause.message || 'Crop utuh soal kompleks gagal dimuat.') })
    return () => { active = false }
  }, [scan?.sheetId, activeKey])

  const saveAnswer = async (answers: string[]) => {
    if (!scan || !activeAnswer || saving) return
    if (!actorName.trim()) { setError('Isi nama petugas sebelum menyimpan verifikasi.'); return }
    if (activeAnswer.sectionCode !== 'B' && answers.length > 1) { setError('Pilih satu jawaban saja untuk PG atau pernyataan kompleks.'); return }
    setSaving(true)
    setError('')
    setNotice('')
    window.localStorage.setItem('mga-omr-verification-actor', actorName.trim())
    try {
      const updated = await Management.SaveVerifiedAnswer({
        sheetId: scan.sheetId,
        sectionCode: activeAnswer.sectionCode,
        questionNumber: activeAnswer.questionNumber,
        subquestionNumber: activeAnswer.subquestionNumber,
        selectedAnswers: answers,
        actorName: actorName.trim(),
        reason: reason.trim(),
      })
      setScan((current) => current ? { ...updated, preview: current.preview, grayscalePreview: current.grayscalePreview, processedPreview: current.processedPreview, overlayPreview: current.overlayPreview } : updated)
      const remaining = (updated.answers ?? []).filter((answer) => answer.readingStatus === 'review')
      if (remaining.length) selectReading(remaining[0])
      else { setActiveKey(''); setSelectedAnswers([]) }
      setNotice(updated.gradingNotice || 'Verifikasi tersimpan dan nilai dihitung ulang.')
      setQueue((await Management.ListVerificationQueue(examID)) ?? [])
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Verifikasi gagal disimpan.') }
    finally { setSaving(false) }
  }

  const toggleChoice = (optionCode: string, checked: boolean) => {
    if (!activeAnswer) return
    setEmptyChoiceSelected(false)
    if (activeAnswer.sectionCode !== 'B') {
      setSelectedAnswers(checked ? [optionCode] : [])
      return
    }
    setSelectedAnswers((current) => checked ? [...current, optionCode] : current.filter((answer) => answer !== optionCode))
  }

  return <section className="mx-auto max-w-[1480px] px-4 py-7 md:px-9 md:py-9">
    <PageHeading kicker="FASE 7 · VERIFIKASI MANUAL" title="Periksa jawaban yang meragukan" description="Bandingkan scan asli, hasil normalisasi, dan crop setiap pilihan. Perubahan tersimpan bersama nama petugas dan jejak sebelum/sesudah." />
    {error && <p className="mb-4 border border-[#c68d72] bg-[#2a211e] p-3 text-sm text-[#ffe0d0]" role="alert">{error}</p>}
    {notice && <p className="mb-4 border border-[#71817b] bg-[#192a23] p-3 text-sm text-[#d8f0df]" role="status">{notice}</p>}
    <div className="mb-5 flex flex-col gap-3 border border-[#71817b] bg-[#151e20] p-4 sm:flex-row sm:items-end"><label className="block min-w-0 flex-1 text-xs font-medium text-[#dce5e0]">Filter ujian<select className={`${inputClass} mt-1.5`} value={examID} onChange={(event) => setExamID(Number(event.target.value))} disabled={loading}><option value={0}>Semua ujian</option>{exams.map((exam) => <option key={exam.id} value={exam.id}>{exam.name} · {exam.subject}</option>)}</select></label><p className="text-xs text-[#bdc9c4]">{queue.length} lembar · {queue.reduce((total, item) => total + item.reviewCount, 0)} jawaban menunggu</p></div>
    <div className="grid gap-5 xl:grid-cols-[minmax(260px,0.34fr)_minmax(0,1fr)]">
      <aside className="border border-[#71817b] bg-[#151e20]" aria-label="Antrean lembar yang perlu diverifikasi"><div className="border-b border-[#71817b] px-4 py-3"><h3 className="text-sm font-semibold text-[#e1eae5]">Antrean verifikasi</h3></div>{loading ? <p className="p-4 text-xs text-[#c6efd1]" role="status">Memuat antrean…</p> : queue.length === 0 ? <p className="p-4 text-xs leading-5 text-[#bdc9c4]">Tidak ada jawaban yang menunggu verifikasi.</p> : <ul className="divide-y divide-[#34413d]">{queue.map((item) => <li key={item.sheetId}><button type="button" aria-pressed={selectedSheetID === item.sheetId} onClick={() => void openSheet(item)} className={`min-h-16 w-full px-4 py-3 text-left hover:bg-[#1b2727] ${selectedSheetID === item.sheetId ? 'bg-[#1d3028]' : ''}`}><span className="flex items-center justify-between gap-2"><span className="text-xs font-medium text-[#e1eae5]">Lembar {item.sheetId}</span><span className="font-mono text-[10px] text-[#f1ddb9]">{item.reviewCount} perlu</span></span><span className="mt-1 block truncate text-[11px] text-[#bdc9c4]">{item.examName} · {item.scannedAt}</span></button></li>)}</ul>}</aside>
      <div className="min-w-0 space-y-5">
        {detailLoading && <p className="border border-[#71817b] bg-[#151e20] p-4 text-sm text-[#c6efd1]" role="status">Membuka lembar scan…</p>}
        {!scan && !detailLoading && <div className="grid min-h-60 place-items-center border border-[#71817b] bg-[#151e20] p-6 text-center"><p className="max-w-md text-sm leading-6 text-[#bdc9c4]">Pilih lembar dari antrean untuk membandingkan tanda dan memperbaiki jawaban.</p></div>}
        {scan && <>
          <section className="border border-[#71817b] bg-[#151e20]" aria-labelledby="verification-images-heading"><div className="border-b border-[#71817b] px-4 py-3"><h3 id="verification-images-heading" className="text-sm font-semibold text-[#e1eae5]">Lembar {scan.sheetId} · perbandingan gambar</h3><p className="mt-1 text-xs text-[#bdc9c4]">Gambar asli tidak diubah. Normalisasi hanya dipakai untuk membantu pemeriksaan.</p></div><div className="grid gap-4 p-4 lg:grid-cols-3"><figure><figcaption className="mb-2 text-xs font-medium text-[#dce5e0]">Scan asli</figcaption><div className="grid min-h-52 place-items-center border border-[#71817b] bg-[#101719] p-2"><img src={scan.preview} alt="Scan asli lembar jawaban, tidak diubah" className="max-h-[55vh] max-w-full object-contain" /></div></figure><figure><figcaption className="mb-2 text-xs font-medium text-[#dce5e0]">Hasil normalisasi grayscale</figcaption><div className="grid min-h-52 place-items-center border border-[#71817b] bg-[#101719] p-2"><img src={scan.grayscalePreview} alt="Hasil normalisasi grayscale untuk pemeriksaan" className="max-h-[55vh] max-w-full object-contain" /></div></figure><figure><figcaption className="mb-2 text-xs font-medium text-[#dce5e0]">Hasil threshold</figcaption><div className="grid min-h-52 place-items-center border border-[#71817b] bg-[#101719] p-2"><img src={scan.processedPreview} alt="Hasil threshold hitam putih" className="max-h-[55vh] max-w-full object-contain" /></div></figure></div></section>
          <section className="border border-[#71817b] bg-[#151e20]" aria-labelledby="answer-verification-heading"><div className="border-b border-[#71817b] px-4 py-3"><h3 id="answer-verification-heading" className="text-sm font-semibold text-[#e1eae5]">Jawaban yang perlu diperiksa</h3></div>
            {activeAnswers.length === 0 ? <p className="p-4 text-sm text-[#c6efd1]" role="status">Semua jawaban pada lembar ini sudah diverifikasi.</p> : <div className="grid gap-0 lg:grid-cols-[minmax(180px,0.36fr)_minmax(0,1fr)]">
              <nav className="border-b border-[#71817b] lg:border-b-0 lg:border-r" aria-label="Jawaban ambigu pada lembar ini"><ul className="divide-y divide-[#34413d]">{activeAnswers.map((answer) => { const key = `${answer.sectionCode}/${answer.questionNumber}/${answer.subquestionNumber}`; return <li key={key}><button type="button" aria-current={activeKey === key ? 'true' : undefined} onClick={() => selectReading(answer)} className={`min-h-12 w-full px-4 py-3 text-left text-xs hover:bg-[#1b2727] ${activeKey === key ? 'bg-[#1d3028] text-white' : 'text-[#e1eae5]'}`}><span className="font-mono">{answer.sectionCode}-{answer.questionNumber}{answer.subquestionNumber ? `.${answer.subquestionNumber}` : ''}</span><span className="ml-2 text-[11px] text-[#f1ddb9]">{answer.reason || 'Perlu diperiksa'}</span></button></li>})}</ul></nav>
              {activeAnswer && <div className="min-w-0 p-4"><div className="flex flex-wrap items-start justify-between gap-3"><div><p className="font-mono text-xs text-[#c6efd1]">{activeAnswer.sectionCode}-{activeAnswer.questionNumber}{activeAnswer.subquestionNumber ? `.${activeAnswer.subquestionNumber}` : ''}</p><p className="mt-1 text-xs leading-5 text-[#f1ddb9]">Alasan sistem: {activeAnswer.reason || 'Tanda tidak meyakinkan.'}</p><p className="mt-1 text-xs text-[#bdc9c4]">Pilihan sistem: {detectedAnswers.map((code) => activeOptions.find((option) => option.optionCode === code)?.optionLabel ?? code).join(', ') || 'Tidak ada pilihan terbaca'} · keyakinan {Math.round(activeAnswer.confidence * 100)}%</p>{activeAnswer.sectionCode !== 'B' && detectedAnswers.length > 1 && <p className="mt-2 text-xs text-[#f1ddb9]" role="status">Sistem mendeteksi beberapa pilihan. Pilih satu jawaban yang benar menurut lembar.</p>}</div><span className="border border-[#c68d72] px-2 py-1 font-mono text-[10px] text-[#f1ddb9]">PERLU VERIFIKASI</span></div>
                {activeAnswer.sectionCode === 'C' && <figure className="mt-4 border border-[#9eb8aa] bg-[#101719] p-3"><figcaption className="mb-2 text-xs font-semibold text-[#e1eae5]">Soal C-{activeAnswer.questionNumber} · seluruh tabel pernyataan</figcaption>{complexQuestionCrop ? <img src={complexQuestionCrop} alt={`Seluruh tabel jawaban kompleks soal ${activeAnswer.questionNumber}`} className="mx-auto max-h-[420px] max-w-full object-contain" /> : <p className="text-xs text-[#bdc9c4]" role="status">Memuat crop satu soal…</p>}</figure>}
                <div className="mt-4"><h4 className="text-xs font-semibold text-[#e1eae5]">Crop tiap area pilihan · pernyataan {activeAnswer.sectionCode === 'C' ? `${activeAnswer.subquestionNumber} · kiri ${activeOptions.find((option) => option.optionCode === '1')?.optionLabel ?? 'Benar'} · kanan ${activeOptions.find((option) => option.optionCode === '2')?.optionLabel ?? 'Salah'}` : ''}</h4>{crops.length === 0 ? <p className="mt-2 text-xs text-[#bdc9c4]" role="status">{activeOptions.length ? 'Memuat crop area…' : 'Pilihan area tidak tersedia.'}</p> : <div className="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-3 xl:grid-cols-5">{crops.map((crop) => { const detected = activeOptions.find((option) => option.optionCode === crop.optionCode); return <figure key={crop.optionCode} className={`border p-2 ${detected?.marked ? 'border-[#d8b775] bg-[#2a261d]' : 'border-[#71817b] bg-[#101719]'}`}><figcaption className="mb-1 flex items-center justify-between gap-2 text-[11px] text-[#e1eae5]"><span>{crop.optionLabel || crop.optionCode}</span><span className="text-[10px] text-[#bdc9c4]">{detected?.marked ? 'Terbaca' : 'Kosong'}</span></figcaption><img src={crop.preview} alt={`Crop area pilihan ${crop.optionLabel || crop.optionCode}`} className="mx-auto max-h-24 max-w-full object-contain" /></figure>})}</div>}</div>
                <fieldset className="mt-5 border-t border-[#34413d] pt-4"><legend className="text-xs font-semibold text-[#e1eae5]">Tetapkan jawaban yang benar menurut lembar</legend><div className="mt-2 flex flex-wrap gap-2">{activeOptions.map((option) => { const checked = selectedAnswers.includes(option.optionCode); const single = activeAnswer.sectionCode !== 'B'; return <label key={option.optionCode} className={`flex min-h-11 cursor-pointer items-center gap-2 border px-3 py-2 text-sm ${checked ? 'border-[#9edbb2] bg-[#1d3028] text-[#e1f5e7]' : 'border-[#71817b] bg-[#101719] text-[#e1eae5]'}`}><input className={`h-4 w-4 accent-[#b4ebc5] ${single ? 'rounded-full' : ''}`} type={single ? 'radio' : 'checkbox'} name={`verify-${scan.sheetId}-${activeKey}`} value={option.optionCode} checked={checked} onChange={(event) => toggleChoice(option.optionCode, event.target.checked)} /><span>{option.optionLabel || option.optionCode}</span>{option.marked && <span className="text-[10px] text-[#f1ddb9]">terdeteksi</span>}</label>})}{activeAnswer.sectionCode === 'A' && <label className={`flex min-h-11 cursor-pointer items-center gap-2 border px-3 py-2 text-sm ${emptyChoiceSelected ? 'border-[#9edbb2] bg-[#1d3028] text-[#e1f5e7]' : 'border-[#71817b] bg-[#101719] text-[#e1eae5]'}`}><input className="h-4 w-4 accent-[#b4ebc5]" type="radio" name={`verify-${scan.sheetId}-${activeKey}`} value="blank" checked={emptyChoiceSelected} onChange={() => { setSelectedAnswers([]); setEmptyChoiceSelected(true) }} />Kosong</label>}</div></fieldset>
                <div className="mt-4 grid gap-3 sm:grid-cols-2"><label className="block text-xs font-medium text-[#dce5e0]">Nama petugas<input className={`${inputClass} mt-1.5`} value={actorName} maxLength={160} onChange={(event) => setActorName(event.target.value)} autoComplete="name" required /></label><label className="block text-xs font-medium text-[#dce5e0]">Catatan verifikasi <span className="font-normal text-[#bdc9c4]">(opsional)</span><input className={`${inputClass} mt-1.5`} value={reason} maxLength={500} onChange={(event) => setReason(event.target.value)} placeholder="Contoh: pilihan B terlihat dicoret" /></label></div>
                <div className="mt-4 flex flex-wrap gap-2"><button type="button" className={primaryButton} onClick={() => void saveAnswer(selectedAnswers)} disabled={saving || (selectedAnswers.length === 0 && !emptyChoiceSelected) || !actorName.trim()}>{saving ? 'Menyimpan…' : 'Simpan jawaban'}</button><button type="button" className={secondaryButton} onClick={() => void saveAnswer([])} disabled={saving || !actorName.trim()}>Tandai kosong</button></div>
              </div>}
            </div>}
          </section>
        </>}
      </div>
    </div>
  </section>
}

function ManualImageReader({ result, template, onSaved }: {
  result: NonNullable<Awaited<ReturnType<typeof Management.GetScannedSheet>>>
  template: Definition | null
  onSaved: (result: Awaited<ReturnType<typeof Management.GetScannedSheet>>) => void
}) {
  type SectionCode = 'A' | 'B' | 'C'
  type Selection = { x: number; y: number; width: number; height: number }
  type ResizeHandle = 'n' | 's' | 'e' | 'w' | 'ne' | 'nw' | 'se' | 'sw'
  type ColumnAdjustment = { offsetXPercent: number; widthPercent: number }
  const [section, setSection] = useState<SectionCode>('A')
  const [zoom, setZoom] = useState(1)
  const columnStorageKey = `mga-omr-manual-columns-${result.sheetId}`
  const [selections, setSelections] = useState<Partial<Record<SectionCode, Selection>>>({})
  const [columnAdjustments, setColumnAdjustments] = useState<Partial<Record<SectionCode, Record<string, ColumnAdjustment>>>>(() => {
    try { return JSON.parse(window.localStorage.getItem(columnStorageKey) ?? '{}') as Partial<Record<SectionCode, Record<string, ColumnAdjustment>>> }
    catch { return {} }
  })
  const selection = selections[section] ?? null
  const [actor, setActor] = useState(() => window.localStorage.getItem('mga-omr-verification-actor') ?? '')
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')
  const imageFrame = useRef<HTMLDivElement>(null)
  const dragStart = useRef<{ x: number; y: number; mode: 'draw' | 'move' | 'resize'; selection?: Selection; handle?: ResizeHandle } | null>(null)
  const sectionNames: Record<SectionCode, string> = { A: 'PG', B: 'PG campuran', C: 'Kompleks' }
  const sectionAnswers = (result.answers ?? []).filter((answer) => answer.sectionCode === section)
  const areas = (template?.areas ?? []).filter((area) => area.section === section)
  const columnOptions = Array.from(new Map(areas.map((area) => [area.optionCode, area.optionLabel])).entries()).map(([optionCode, optionLabel]) => ({ optionCode, optionLabel }))
  const sectionAdjustments = columnAdjustments[section] ?? {}
  const adjustmentKey = (questionNumber: number, optionCode: string) => `${questionNumber}:${optionCode}`
  const getColumnAdjustment = (optionCode: string, questionNumber = 0) => sectionAdjustments[adjustmentKey(questionNumber, optionCode)] ?? (questionNumber ? sectionAdjustments[adjustmentKey(0, optionCode)] : undefined) ?? sectionAdjustments[optionCode] ?? { offsetXPercent: 0, widthPercent: 0 }
  useEffect(() => { window.localStorage.setItem(columnStorageKey, JSON.stringify(columnAdjustments)) }, [columnAdjustments, columnStorageKey])
  const overlayBounds = (() => {
    if (areas.length === 0) return null
    const firstCode = section === 'A' ? 'A' : '1'
    const secondCode = section === 'A' ? 'B' : '2'
    let leftPadding = 0
    const first = areas.find((area) => area.optionCode === firstCode)
    const second = first && areas.find((area) => area.questionNumber === first.questionNumber && area.subquestionNumber === first.subquestionNumber && area.optionCode === secondCode)
    if (first && second) leftPadding = second.x - first.x
    let topPadding = 0
    if (section === 'C') {
      const top = areas.find((area) => area.subquestionNumber === 1)
      const next = top && areas.find((area) => area.questionNumber === top.questionNumber && area.subquestionNumber === 2 && area.optionCode === top.optionCode)
      if (top && next) topPadding = next.y - top.y
    }
    const minX = Math.min(...areas.map((area) => area.x)) - leftPadding
    const minY = Math.min(...areas.map((area) => area.y)) - topPadding
    const rightPadding = (area: (typeof areas)[number]) => section === 'C' && [8, 14, 20].includes(area.questionNumber) && area.optionCode === '2' ? 4 : 0
    const maxX = Math.max(...areas.map((area) => area.x + area.width + rightPadding(area)))
    const maxY = Math.max(...areas.map((area) => area.y + area.height))
    return { minX, minY, width: maxX - minX, height: maxY - minY }
  })()
  const point = (event: PointerEvent<HTMLDivElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    return { x: Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width)), y: Math.max(0, Math.min(1, (event.clientY - rect.top) / rect.height)) }
  }
  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return
    event.currentTarget.setPointerCapture(event.pointerId)
    const start = point(event)
    const handle = (event.target as HTMLElement).closest<HTMLElement>('[data-resize]')?.dataset.resize as ResizeHandle | undefined
    const insideSelection = selection && start.x >= selection.x && start.x <= selection.x + selection.width && start.y >= selection.y && start.y <= selection.y + selection.height
    dragStart.current = { ...start, mode: handle ? 'resize' : insideSelection ? 'move' : 'draw', selection: (handle || insideSelection) ? selection ?? undefined : undefined, handle }
    if (!handle && !insideSelection) setSelections((current) => ({ ...current, [section]: { x: start.x, y: start.y, width: 0, height: 0 } }))
    setError(''); setMessage('')
  }
  const onPointerMove = (event: PointerEvent<HTMLDivElement>) => {
    if (!dragStart.current) return
    const next = point(event), start = dragStart.current
    if (start.mode === 'move' && start.selection) {
      const moved = start.selection
      const x = Math.max(0, Math.min(1 - moved.width, moved.x + next.x - start.x))
      const y = Math.max(0, Math.min(1 - moved.height, moved.y + next.y - start.y))
      setSelections((current) => ({ ...current, [section]: { ...moved, x, y } }))
      return
    }
    if (start.mode === 'resize' && start.selection && start.handle) {
      const original = start.selection
      let left = original.x, right = original.x + original.width
      let top = original.y, bottom = original.y + original.height
      const minWidth = 0.02, minHeight = 0.01
      if (start.handle.includes('w')) left = Math.max(0, Math.min(next.x, right - minWidth))
      if (start.handle.includes('e')) right = Math.min(1, Math.max(next.x, left + minWidth))
      if (start.handle.includes('n')) top = Math.max(0, Math.min(next.y, bottom - minHeight))
      if (start.handle.includes('s')) bottom = Math.min(1, Math.max(next.y, top + minHeight))
      setSelections((current) => ({ ...current, [section]: { x: left, y: top, width: right-left, height: bottom-top } }))
      return
    }
    setSelections((current) => ({ ...current, [section]: { x: Math.min(start.x, next.x), y: Math.min(start.y, next.y), width: Math.abs(start.x-next.x), height: Math.abs(start.y-next.y) } }))
  }
  const onPointerUp = (event: PointerEvent<HTMLDivElement>) => { if (dragStart.current) { onPointerMove(event); dragStart.current = null } }
  const onSelectionKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (!selection || !['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'].includes(event.key)) return
    event.preventDefault()
    const step = event.shiftKey ? 0.01 : 0.002
    const dx = event.key === 'ArrowLeft' ? -step : event.key === 'ArrowRight' ? step : 0
    const dy = event.key === 'ArrowUp' ? -step : event.key === 'ArrowDown' ? step : 0
    setSelections((current) => ({ ...current, [section]: { ...selection, x: Math.max(0, Math.min(1-selection.width, selection.x+dx)), y: Math.max(0, Math.min(1-selection.height, selection.y+dy)) } }))
  }
  const updateSelectionValue = (field: keyof Selection, percent: number) => {
    if (!selection || !Number.isFinite(percent)) return
    const value = Math.max(0, Math.min(100, percent)) / 100
    setSelections((current) => {
      const existing = current[section]
      if (!existing) return current
      if (field === 'x') {
        const x = Math.min(value, 1 - existing.width)
        return { ...current, [section]: { ...existing, x } }
      }
      if (field === 'y') {
        const y = Math.min(value, 1 - existing.height)
        return { ...current, [section]: { ...existing, y } }
      }
      if (field === 'width') {
        const width = Math.max(0.02, Math.min(value, 1 - existing.x))
        return { ...current, [section]: { ...existing, width } }
      }
      const height = Math.max(0.01, Math.min(value, 1 - existing.y))
      return { ...current, [section]: { ...existing, height } }
    })
  }
  const updateColumnAdjustment = (optionCode: string, field: keyof ColumnAdjustment, percent: number, questionNumber = 0) => {
    if (!Number.isFinite(percent)) return
    const value = Math.max(-10, Math.min(10, percent))
    const key = adjustmentKey(questionNumber, optionCode)
    const inherited = getColumnAdjustment(optionCode, questionNumber)
    setColumnAdjustments((current) => ({
      ...current,
      [section]: { ...(current[section] ?? {}), [key]: { ...inherited, ...(current[section]?.[key] ?? {}), [field]: value } },
    }))
  }
  const read = async () => {
    if (!selection || !template || busy) return
    if (!actor.trim()) { setError('Nama petugas wajib diisi.'); return }
    if (selection.width < 0.02 || selection.height < 0.01) { setError('Pilih seluruh blok jawaban, bukan satu baris.'); return }
    setBusy(true); setError(''); setMessage(''); window.localStorage.setItem('mga-omr-verification-actor', actor.trim())
    try {
      const adjustmentInputs = [0, ...(section === 'C' ? [29, 35] : [])].flatMap((questionNumber) => columnOptions.map((column) => ({ questionNumber, optionCode: column.optionCode, ...getColumnAdjustment(column.optionCode, questionNumber) })))
      const updated = await Management.ReadManualSection({ sheetId: result.sheetId, sectionCode: section, regionX: selection.x, regionY: selection.y, regionWidth: selection.width, regionHeight: selection.height, columnAdjustments: adjustmentInputs, actorName: actor.trim(), reason: reason.trim() })
      onSaved(updated)
      const answers = (updated.answers ?? []).filter((answer) => answer.sectionCode === section)
      const reviewCount = answers.filter((answer) => answer.readingStatus === 'review').length
      const blankCount = answers.filter((answer) => answer.readingStatus === 'blank').length
      setMessage(`${sectionNames[section]} dibaca: ${answers.length} respons, ${reviewCount} perlu verifikasi, ${blankCount} kosong.${updated.gradingNotice ? ` ${updated.gradingNotice}` : ''}`)
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Pembacaan blok gagal.') }
    finally { setBusy(false) }
  }
  return <section className="mt-5 border border-[#71817b] bg-[#101719]" aria-labelledby="manual-image-reading-heading">
    <div className="border-b border-[#71817b] px-4 py-3"><p className="font-mono text-[10px] tracking-[0.12em] text-[#b4ebc5]">PEMBACAAN MANUAL DARI GAMBAR</p><h4 id="manual-image-reading-heading" className="mt-1 text-sm font-semibold text-[#e1eae5]">Pilih satu blok jawaban</h4><p className="mt-1 text-xs leading-5 text-[#bdc9c4]">Tarik untuk memilih seluruh tabel pada hasil Threshold Otsu. Geser blok terpilih untuk merapikan posisinya; garis overlay menunjukkan area opsi template yang akan dibaca.</p></div>
    <div className="grid gap-4 p-4 lg:grid-cols-[minmax(220px,0.34fr)_minmax(0,1fr)]">
      <div className="space-y-3">
        <label className="block text-xs font-medium text-[#dce5e0]">Jenis jawaban<select className={`${inputClass} mt-1.5`} value={section} onChange={(event) => { setSection(event.target.value as SectionCode); setError(''); setMessage('') }}><option value="A">PG</option><option value="B">PG campuran</option><option value="C">Kompleks</option></select></label>
        <p className="border-l-2 border-[#d8b775] bg-[#24231f] px-3 py-2 text-xs leading-5 text-[#f1ddb9]">{areas.length ? `${areas.length} area opsi template akan dipetakan ke blok ${sectionNames[section]}. Pastikan seluruh baris jawaban masuk dalam seleksi.` : 'Bagian ini belum memiliki area pada template.'}</p>
        <label className="block text-xs font-medium text-[#dce5e0]">Nama petugas<input className={`${inputClass} mt-1.5`} value={actor} maxLength={160} onChange={(event) => setActor(event.target.value)} autoComplete="name" /></label>
        <label className="block text-xs font-medium text-[#dce5e0]">Catatan <span className="font-normal text-[#bdc9c4]">(opsional)</span><input className={`${inputClass} mt-1.5`} value={reason} maxLength={500} onChange={(event) => setReason(event.target.value)} placeholder="Contoh: blok dipilih manual" /></label>
        <button type="button" className={primaryButton} onClick={() => void read()} disabled={busy || !actor.trim() || !selection || !areas.length}>{busy ? 'Membaca blok?' : `Baca blok ${sectionNames[section]}`}</button>
        {error && <p className="text-xs leading-5 text-[#ffe0d0]" role="alert">{error}</p>}{message && <p className="text-xs leading-5 text-[#c6efd1]" role="status">{message}</p>}
      </div>
      <div className="min-w-0 space-y-3">
        <div>
          <div className="mb-2 flex flex-wrap items-center justify-between gap-3">
            <p className="text-xs font-medium text-[#dce5e0]">Threshold Otsu · tarik untuk memilih blok {sectionNames[section]}; seret pegangan untuk mengubah ukuran.</p>
            <label className="flex items-center gap-2 text-xs text-[#dce5e0]">Zoom
              <input aria-label="Zoom gambar scan" type="range" min="1" max="4" step="0.25" value={zoom} onChange={(event) => setZoom(Number(event.target.value))} className="w-32 accent-[#b4ebc5]" />
              <output className="min-w-12 font-mono text-[#c6efd1]">{Math.round(zoom * 100)}%</output>
            </label>
          </div>
          <div className="max-h-[65vh] overflow-auto border border-[#71817b] bg-[#151e20] p-2">
            <div ref={imageFrame} role="group" aria-label={`Gambar Threshold Otsu dan seleksi blok ${sectionNames[section]}. Gunakan tombol panah untuk menggeser seleksi, Shift dan tombol panah untuk langkah lebih besar.`} tabIndex={selection ? 0 : -1} onKeyDown={onSelectionKeyDown} style={{ width: `${zoom * 100}%` }} className={`relative block touch-none select-none ${selection ? 'cursor-move focus-visible:outline focus-visible:outline-2 focus-visible:outline-[#b4ebc5]' : 'cursor-crosshair'}`} onPointerDown={onPointerDown} onPointerMove={onPointerMove} onPointerUp={onPointerUp} onPointerCancel={onPointerUp}>
              <img src={result.processedPreview} alt="Hasil Threshold Otsu untuk memilih blok jawaban" draggable={false} className="pointer-events-none block h-auto w-full max-w-none" />
              {selection && <>
                <div className="pointer-events-none absolute border-2 border-[#f1c96b] bg-[#f1c96b]/10" style={{ left: `${selection.x * 100}%`, top: `${selection.y * 100}%`, width: `${selection.width * 100}%`, height: `${selection.height * 100}%` }} />
                {overlayBounds && areas.length > 0 && <svg className="pointer-events-none absolute inset-0 h-full w-full" viewBox="0 0 1000 1000" preserveAspectRatio="none" aria-hidden="true">{areas.map((area) => { const adjustment = getColumnAdjustment(area.optionCode, section === 'C' && [29, 35].includes(area.questionNumber) ? area.questionNumber : 0); return <rect key={area.id} x={(selection.x + (area.x - overlayBounds.minX) / overlayBounds.width * selection.width + adjustment.offsetXPercent / 100 * selection.width) * 1000} y={(selection.y + (area.y - overlayBounds.minY) / overlayBounds.height * selection.height) * 1000} width={((area.width + (section === 'C' && [8, 14, 20].includes(area.questionNumber) && area.optionCode === '2' ? 4 : 0)) / overlayBounds.width * selection.width + adjustment.widthPercent / 100 * selection.width) * 1000} height={area.height / overlayBounds.height * selection.height * 1000} fill="none" stroke="#ff653d" strokeWidth="1.4" />})}</svg>}
                {[
                  { id: 'nw', x: selection.x, y: selection.y, label: 'kiri atas' },
                  { id: 'n', x: selection.x + selection.width / 2, y: selection.y, label: 'atas' },
                  { id: 'ne', x: selection.x + selection.width, y: selection.y, label: 'kanan atas' },
                  { id: 'e', x: selection.x + selection.width, y: selection.y + selection.height / 2, label: 'kanan' },
                  { id: 'se', x: selection.x + selection.width, y: selection.y + selection.height, label: 'kanan bawah' },
                  { id: 's', x: selection.x + selection.width / 2, y: selection.y + selection.height, label: 'bawah' },
                  { id: 'sw', x: selection.x, y: selection.y + selection.height, label: 'kiri bawah' },
                  { id: 'w', x: selection.x, y: selection.y + selection.height / 2, label: 'kiri' },
                ].map((handle) => <span key={handle.id} data-resize={handle.id} aria-hidden="true" title={`Ubah batas ${handle.label}`} className="absolute z-10 h-3 w-3 -translate-x-1/2 -translate-y-1/2 cursor-crosshair border-2 border-[#101719] bg-[#f1c96b]" style={{ left: `${handle.x * 100}%`, top: `${handle.y * 100}%` }} />)}
              </>}
            </div>
          </div>
          {selection && <fieldset className="mt-3 border border-[#34413d] p-3"><legend className="px-1 text-xs font-semibold text-[#e1eae5]">Posisi dan ukuran blok (%)</legend><p className="mb-2 text-[11px] text-[#bdc9c4]">Ubah nilai untuk menyelaraskan kotak seleksi dan seluruh overlay merah.</p><div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <label className="block text-[11px] text-[#dce5e0]">Kiri<input className={`${inputClass} mt-1 !min-h-9 !px-2 !py-1 text-xs`} type="number" min="0" max={((1-selection.width)*100).toFixed(1)} step="0.1" value={(selection.x*100).toFixed(1)} onChange={(event) => updateSelectionValue('x', Number(event.target.value))} /></label>
            <label className="block text-[11px] text-[#dce5e0]">Atas<input className={`${inputClass} mt-1 !min-h-9 !px-2 !py-1 text-xs`} type="number" min="0" max={((1-selection.height)*100).toFixed(1)} step="0.1" value={(selection.y*100).toFixed(1)} onChange={(event) => updateSelectionValue('y', Number(event.target.value))} /></label>
            <label className="block text-[11px] text-[#dce5e0]">Lebar<input className={`${inputClass} mt-1 !min-h-9 !px-2 !py-1 text-xs`} type="number" min="2" max={((1-selection.x)*100).toFixed(1)} step="0.1" value={(selection.width*100).toFixed(1)} onChange={(event) => updateSelectionValue('width', Number(event.target.value))} /></label>
            <label className="block text-[11px] text-[#dce5e0]">Tinggi<input className={`${inputClass} mt-1 !min-h-9 !px-2 !py-1 text-xs`} type="number" min="1" max={((1-selection.y)*100).toFixed(1)} step="0.1" value={(selection.height*100).toFixed(1)} onChange={(event) => updateSelectionValue('height', Number(event.target.value))} /></label>
          </div><div className="mt-3 border-t border-[#34413d] pt-3"><h5 className="text-xs font-semibold text-[#e1eae5]">Penyetelan per kolom opsi</h5><p className="mt-1 text-[11px] text-[#bdc9c4]">Geser mengatur posisi kiri/kanan; Lebar memperlebar atau mempersempit kolom. Penyetelan umum berlaku ke semua nomor, lalu nomor khusus dapat diatur terpisah.</p>
            <div className="mt-2 grid gap-2 sm:grid-cols-2">{columnOptions.map((column) => { const adjustment = getColumnAdjustment(column.optionCode); return <fieldset key={column.optionCode} className="min-w-0 border border-[#34413d] p-2"><legend className="px-1 text-[11px] font-semibold text-[#e1eae5]">Semua nomor · Kolom {column.optionCode} · {column.optionLabel}</legend><div className="grid grid-cols-2 gap-2"><label className="text-[10px] text-[#bdc9c4]">Geser (% blok)<input className={`${inputClass} mt-1 !min-h-8 !px-2 !py-1 text-xs`} type="number" min="-10" max="10" step="0.1" value={adjustment.offsetXPercent} onChange={(event) => updateColumnAdjustment(column.optionCode, 'offsetXPercent', Number(event.target.value))} /></label><label className="text-[10px] text-[#bdc9c4]">Lebar (% blok)<input className={`${inputClass} mt-1 !min-h-8 !px-2 !py-1 text-xs`} type="number" min="-10" max="10" step="0.1" value={adjustment.widthPercent} onChange={(event) => updateColumnAdjustment(column.optionCode, 'widthPercent', Number(event.target.value))} /></label></div></fieldset>})}</div>
            {section === 'C' && [29, 35].map((questionNumber) => <fieldset key={questionNumber} className="mt-3 border border-[#71817b] p-3"><legend className="px-1 text-xs font-semibold text-[#e1eae5]">Khusus soal {questionNumber}</legend><p className="text-[11px] text-[#bdc9c4]">Geser dan lebar kolom soal {questionNumber} berdiri sendiri; tidak mengubah soal lain.</p><div className="mt-2 grid gap-2 sm:grid-cols-2">{columnOptions.map((column) => { const adjustment = getColumnAdjustment(column.optionCode, questionNumber); return <fieldset key={column.optionCode} className="min-w-0 border border-[#34413d] p-2"><legend className="px-1 text-[11px] font-semibold text-[#e1eae5]">Kolom {column.optionCode} · {column.optionLabel}</legend><div className="grid grid-cols-2 gap-2"><label className="text-[10px] text-[#bdc9c4]">Geser (% blok)<input className={`${inputClass} mt-1 !min-h-8 !px-2 !py-1 text-xs`} type="number" min="-10" max="10" step="0.1" value={adjustment.offsetXPercent} onChange={(event) => updateColumnAdjustment(column.optionCode, 'offsetXPercent', Number(event.target.value), questionNumber)} /></label><label className="text-[10px] text-[#bdc9c4]">Lebar (% blok)<input className={`${inputClass} mt-1 !min-h-8 !px-2 !py-1 text-xs`} type="number" min="-10" max="10" step="0.1" value={adjustment.widthPercent} onChange={(event) => updateColumnAdjustment(column.optionCode, 'widthPercent', Number(event.target.value), questionNumber)} /></label></div></fieldset>})}</div></fieldset>)}
          </div></fieldset>}
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <button type="button" className={`${secondaryButton} !min-h-9 !px-3 !py-1.5 !text-xs`} onClick={() => setSelections((current) => ({ ...current, [section]: undefined }))} disabled={!selection}>Hapus seleksi {sectionNames[section]}</button>
            <span className="text-[11px] text-[#bdc9c4]">Geser bagian dalam kotak untuk memindahkan; seret titik kuning untuk mengatur ukuran. Zoom membantu menyelaraskan garis oranye.</span>
          </div>
        </div>
        <div className="border border-[#34413d]"><h5 className="border-b border-[#34413d] px-3 py-2 text-xs font-semibold text-[#e1eae5]">Respons bagian {sectionNames[section]} saat ini</h5><div className="max-h-48 overflow-auto"><table className="w-full text-left text-xs"><thead className="sticky top-0 bg-[#182123] text-[#bdc9c4]"><tr><th className="px-3 py-2">Nomor</th><th className="px-3 py-2">Terbaca</th><th className="px-3 py-2">Status</th></tr></thead><tbody>{sectionAnswers.map((answer) => <tr key={`${answer.questionNumber}-${answer.subquestionNumber}`} className="border-t border-[#34413d]"><td className="px-3 py-2">{answer.questionNumber}{answer.subquestionNumber ? `.${answer.subquestionNumber}` : ''}</td><td className="px-3 py-2">{answer.selectedAnswers?.join(', ') || '?'}</td><td className="px-3 py-2">{answer.readingStatus === 'review' ? 'Perlu verifikasi' : answer.readingStatus === 'blank' ? 'Kosong' : 'Terbaca'}</td></tr>)}</tbody></table>{sectionAnswers.length === 0 && <p className="px-3 py-3 text-xs text-[#bdc9c4]">Belum ada hasil tersimpan untuk bagian ini.</p>}</div></div>
      </div>
    </div>
  </section>
}
function GradingSummary({ grading, notice, busy, onCalculate }: { grading: NonNullable<Awaited<ReturnType<typeof Management.GradeScannedSheet>>> | null; notice: string; busy: boolean; onCalculate: () => void }) {
  const canFinalize = grading?.finalized && grading.totalScore !== null && grading.totalScore !== undefined
  return <section className="mt-5 border border-[#71817b] bg-[#101719]" aria-labelledby="grading-summary-heading">
    <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#71817b] px-4 py-3"><div><h4 id="grading-summary-heading" className="text-sm font-semibold text-[#e1eae5]">Penilaian</h4><p className="mt-1 text-xs text-[#bdc9c4]">PG sederhana satu pilihan ? MCMA exact match ? kategori per pernyataan</p></div><button type="button" className={secondaryButton} onClick={onCalculate} disabled={busy}>{busy ? 'Menghitung?' : grading ? 'Hitung ulang' : 'Hitung nilai'}</button></div>
    {grading ? <div className="p-4"><div className="flex flex-wrap items-end justify-between gap-4"><div><p className="font-mono text-[10px] tracking-[0.12em] text-[#aebcb6]">{canFinalize ? 'NILAI AKHIR' : 'NILAI BELUM FINAL'}</p><p className={`mt-1 text-3xl font-semibold ${canFinalize ? 'text-[#c6efd1]' : 'text-[#f1ddb9]'}`}>{canFinalize ? `${grading.totalScore?.toFixed(2)} / 100` : `${grading.earnedPoints} / ${grading.possiblePoints} poin pasti`}</p></div><p className="text-xs text-[#bdc9c4]">Kunci versi {grading.answerKeyVersion} ? kategori dinilai per pernyataan</p></div><div className="mt-4 grid grid-cols-2 gap-2 sm:grid-cols-4">{[['Benar', grading.correctCount], ['Salah', grading.wrongCount], ['Kosong', grading.blankCount], ['Verifikasi', grading.reviewCount]].map(([label, count]) => <div key={label} className="border border-[#34413d] px-3 py-2"><p className="text-[11px] text-[#bdc9c4]">{label}</p><p className="mt-1 font-mono text-sm text-[#e1eae5]">{count}</p></div>)}</div>{!canFinalize && <p className="mt-3 text-xs leading-5 text-[#f1ddb9]" role="status">Jawaban berstatus Perlu verifikasi belum dihitung sebagai benar atau salah. Nilai akhir baru tersedia setelah semua jawaban ambigu diperiksa.</p>}</div> : <p className="p-4 text-xs leading-5 text-[#bdc9c4]" role="status">{notice || 'Hitung nilai setelah kunci jawaban tersedia. Soal dengan status verifikasi akan menahan nilai akhir.'}</p>}
  </section>
}

function ResultsPage({ openPage }: { openPage: (page: Page) => void }) {
  type AnswerDetail = NonNullable<Awaited<ReturnType<typeof Management.GetStudentAnswerDetails>>>[number]
  const [exams, setExams] = useState<Exam[]>([])
  const [students, setStudents] = useState<Student[]>([])
  const [examID, setExamID] = useState(0)
  const [rows, setRows] = useState<NonNullable<Awaited<ReturnType<typeof Management.ListGradingResults>>>>([])
  const [loading, setLoading] = useState(true)
  const [downloading, setDownloading] = useState(false)
  const [busySheet, setBusySheet] = useState(0)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [detailSheetID, setDetailSheetID] = useState(0)
  const [detailsBySheet, setDetailsBySheet] = useState<Record<number, AnswerDetail[]>>({})
  const [detailLoadingID, setDetailLoadingID] = useState(0)
  const [detailError, setDetailError] = useState('')
  const [editingAnswer, setEditingAnswer] = useState<{ sheetID: number; answer: AnswerDetail } | null>(null)
  const [manualSelections, setManualSelections] = useState<string[]>([])
  const [manualActor, setManualActor] = useState('')
  const [manualReason, setManualReason] = useState('')
  const [savingManualAnswer, setSavingManualAnswer] = useState(false)
  const [editingStudentSheet, setEditingStudentSheet] = useState(0)
  const [selectedStudentID, setSelectedStudentID] = useState(0)
  const [savingStudentAssignment, setSavingStudentAssignment] = useState(false)
  useEffect(() => {
    Promise.all([Management.ListExams(''), Management.ListStudents('')]).then(([items, studentRows]) => {
      const available = items ?? []
      setExams(available)
      setStudents(studentRows ?? [])
      const preferred = Number(window.localStorage.getItem('mga-omr-scan-exam-id'))
      setExamID(available.some((exam) => exam.id === preferred) ? preferred : (available[0]?.id ?? 0))
    }).catch((cause: Error) => setError(cause.message || 'Daftar ujian atau siswa gagal dimuat.')).finally(() => setLoading(false))
  }, [])
  const reload = async (id: number) => {
    if (!id) { setRows([]); return }
    setLoading(true)
    setError('')
    try { setRows((await Management.ListGradingResults(id)) ?? []) }
    catch (cause) { setError(cause instanceof Error ? cause.message : 'Hasil penilaian gagal dimuat.') }
    finally { setLoading(false) }
  }
  useEffect(() => { void reload(examID) }, [examID])
  const regrade = async (sheetID: number) => {
    setBusySheet(sheetID)
    setError('')
    try { await Management.GradeScannedSheet(sheetID); await reload(examID) }
    catch (cause) { setError(cause instanceof Error ? cause.message : 'Penilaian gagal dihitung.') }
    finally { setBusySheet(0) }
  }
  const openSheet = (sheetID: number) => {
    window.localStorage.setItem('mga-omr-scan-exam-id', String(examID))
    window.localStorage.setItem(`mga-omr-last-sheet-${examID}`, String(sheetID))
    openPage('scan')
  }
  const toggleDetails = async (sheetID: number) => {
    if (detailSheetID === sheetID) { setDetailSheetID(0); setDetailError(''); return }
    setDetailSheetID(sheetID)
    setDetailError('')
    if (detailsBySheet[sheetID]) return
    setDetailLoadingID(sheetID)
    try {
      const details = await Management.GetStudentAnswerDetails(sheetID)
      setDetailsBySheet((current) => ({ ...current, [sheetID]: details ?? [] }))
    } catch (cause) {
      setDetailError(cause instanceof Error ? cause.message : 'Rincian jawaban gagal dimuat.')
    } finally {
      setDetailLoadingID(0)
    }
  }
  const startAnswerCorrection = (sheetID: number, answer: AnswerDetail) => {
    setEditingAnswer({ sheetID, answer })
    setManualSelections(answer.selectedAnswers ?? [])
    setManualReason('')
    setDetailError('')
  }
  const saveAnswerCorrection = async () => {
    if (!editingAnswer || !manualActor.trim()) { setDetailError('Nama petugas wajib diisi untuk mencatat perbaikan.'); return }
    const { sheetID, answer } = editingAnswer
    setSavingManualAnswer(true); setDetailError(''); setError('')
    try {
      await Management.SaveManualAnswer({ sheetId: sheetID, sectionCode: answer.sectionCode, questionNumber: answer.questionNumber, subquestionNumber: answer.subquestionNumber, selectedAnswers: manualSelections, actorName: manualActor.trim(), reason: manualReason.trim() })
      const refreshed = await Management.GetStudentAnswerDetails(sheetID)
      setDetailsBySheet((current) => ({ ...current, [sheetID]: refreshed ?? [] }))
      setEditingAnswer(null); setManualSelections([]); setManualReason('')
      setMessage(`Jawaban ${answer.sectionCode}-${answer.questionNumber}${answer.subquestionNumber ? `.${answer.subquestionNumber}` : ''} diperbaiki. Nilai dihitung ulang.`)
      await reload(examID)
    } catch (cause) { setDetailError(cause instanceof Error ? cause.message : 'Perbaikan jawaban gagal disimpan.') }
    finally { setSavingManualAnswer(false) }
  }
  const startStudentEdit = (sheetID: number, studentID: number) => {
    setEditingStudentSheet(sheetID)
    setSelectedStudentID(studentID)
  }
  const saveStudentAssignment = async (sheetID: number) => {
    setSavingStudentAssignment(true); setError('')
    try {
      await Management.AssignScannedSheetStudent(sheetID, selectedStudentID)
      await reload(examID)
      setEditingStudentSheet(0)
      setMessage(selectedStudentID ? 'Siswa pada lembar berhasil diperbarui.' : 'Tautan siswa pada lembar dihapus.')
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Siswa pada lembar gagal diperbarui.') }
    finally { setSavingStudentAssignment(false) }
  }
  const downloadResults = async () => {
    if (!examID || downloading) return
    setDownloading(true); setError(''); setMessage('')
    try {
      const file = await Management.DownloadGradingResultsExcel(examID)
      const binary = window.atob(file.dataBase64)
      const bytes = Uint8Array.from(binary, (character) => character.charCodeAt(0))
      const url = URL.createObjectURL(new Blob([bytes], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }))
      const link = window.document.createElement('a'); link.href = url; link.download = file.fileName; link.click(); window.setTimeout(() => URL.revokeObjectURL(url), 1000)
      setMessage('Hasil jawaban berhasil diunduh.')
    } catch (cause) { setError(cause instanceof Error ? cause.message : 'Hasil jawaban gagal diunduh.') }
    finally { setDownloading(false) }
  }
  return <section className="mx-auto max-w-[1320px] px-4 py-7 md:px-9 md:py-9"><PageHeading kicker="FASE 6 · MESIN PENILAIAN" title="Hasil & analisis" description="Nilai dihitung dari kunci versi terbaru. Jawaban ambigu ditahan dari nilai akhir sampai diverifikasi." />
    {error && <p className="mb-4 border border-[#c68d72] bg-[#2a211e] p-3 text-sm text-[#ffe0d0]" role="alert">{error}</p>}
    {message && <p className="mb-4 border border-[#9edbb2] bg-[#1d3028] p-3 text-sm text-[#e1f5e7]" role="status">{message}</p>}
    <div className="mb-5 grid gap-4 border border-[#71817b] bg-[#151e20] p-4 md:grid-cols-[minmax(0,1fr)_minmax(18rem,1fr)]"><label className="block min-w-0 text-xs font-medium text-[#dce5e0]">Ujian<select className={`${inputClass} mt-1.5`} value={examID} onChange={(event) => { const selected = Number(event.target.value); setExamID(selected); window.localStorage.setItem('mga-omr-scan-exam-id', String(selected)) }} disabled={loading || exams.length === 0}><option value={0}>{loading ? 'Memuat ujian…' : exams.length ? 'Pilih ujian' : 'Belum ada ujian'}</option>{exams.map((exam) => <option key={exam.id} value={exam.id}>{exam.name} · {exam.subject} · {exam.className || 'Semua kelas'}</option>)}</select></label><p className="text-xs leading-5 text-[#bdc9c4]">Kebijakan saat ini: bobot sama untuk setiap respons; MCMA harus cocok tepat; Bagian C dinilai per pernyataan. Jika ada jawaban Perlu verifikasi, nilai akhir ditahan.</p><div className="md:col-span-2"><button type="button" className={secondaryButton} onClick={() => void downloadResults()} disabled={downloading || loading || !examID || rows.length === 0}>{downloading ? 'Menyiapkan Excel…' : 'Unduh hasil jawaban (.xlsx)'}</button></div></div>
    <div className="border border-[#71817b] bg-[#151e20]">
      <div className="border-b border-[#71817b] px-5 py-3"><h3 className="text-sm font-medium text-[#e1eae5]">Lembar ujian</h3></div>
      {loading ? <p className="p-5 text-sm text-[#c6efd1]" role="status">Memuat hasil…</p> : rows.length === 0 ? <div className="p-6"><p className="text-sm text-[#e1eae5]">Belum ada hasil scan untuk ujian ini.</p><button type="button" className={`${secondaryButton} mt-4`} onClick={() => openPage('scan')}>Buka Scan Jawaban</button></div> : <div className="overflow-x-auto">
        <table className="w-full border-collapse text-left text-xs">
          <thead className="bg-[#1b2727] text-[#dce5e0]"><tr><th className="px-4 py-3 font-medium">Lembar</th><th className="px-4 py-3 font-medium">Nilai</th><th className="px-4 py-3 font-medium">Benar / Salah / Kosong</th><th className="px-4 py-3 font-medium">Verifikasi</th><th className="px-4 py-3 font-medium">Kunci</th><th className="px-4 py-3 font-medium">Tindakan</th></tr></thead>
          <tbody>{rows.map((row) => <Fragment key={row.sheetId}>
            <tr className="border-t border-[#34413d] align-top">
              <td className="px-4 py-3"><p className="font-medium text-[#e1eae5]">{row.studentName || 'Siswa belum ditautkan'}</p><p className="mt-1 font-mono text-[11px] text-[#bdc9c4]">Lembar #{row.sheetId}</p><p className="mt-1 max-w-56 truncate text-[11px] text-[#bdc9c4]">{row.source}</p><p className="mt-1 text-[11px] text-[#9eada7]">{row.scannedAt}</p></td>
              <td className={`whitespace-nowrap px-4 py-3 font-mono font-semibold ${row.finalized ? 'text-[#c6efd1]' : 'text-[#f1ddb9]'}`}>{row.finalized && row.totalScore !== null ? `${row.totalScore.toFixed(2)} / 100` : row.answerKeyVersion ? 'Belum final' : 'Belum dinilai'}</td>
              <td className="whitespace-nowrap px-4 py-3 text-[#dce5e0]">{row.correctCount} / {row.wrongCount} / {row.blankCount}</td>
              <td className="px-4 py-3 text-[#f1ddb9]">{row.reviewCount}</td>
              <td className="px-4 py-3 text-[#dce5e0]">{row.answerKeyVersion ? `v${row.answerKeyVersion}` : '—'}</td>
              <td className="px-4 py-3"><div className="flex flex-wrap gap-2">
                <button type="button" className={`${secondaryButton} !min-h-9 !px-3 !py-1.5`} onClick={() => editingStudentSheet === row.sheetId ? setEditingStudentSheet(0) : startStudentEdit(row.sheetId, row.studentId)} aria-expanded={editingStudentSheet === row.sheetId}>{editingStudentSheet === row.sheetId ? 'Tutup siswa' : 'Ubah siswa'}</button>
                <button type="button" className={`${secondaryButton} !min-h-9 !px-3 !py-1.5`} onClick={() => void toggleDetails(row.sheetId)} aria-expanded={detailSheetID === row.sheetId}>{detailSheetID === row.sheetId ? 'Tutup detail' : 'Detail'}</button>
                <button type="button" className={`${secondaryButton} !min-h-9 !px-3 !py-1.5`} onClick={() => void regrade(row.sheetId)} disabled={busySheet === row.sheetId}>{busySheet === row.sheetId ? 'Menghitung…' : row.answerKeyVersion ? 'Hitung ulang' : 'Hitung nilai'}</button>
                <button type="button" className={`${secondaryButton} !min-h-9 !px-3 !py-1.5`} onClick={() => openSheet(row.sheetId)}>Lihat scan</button>
              </div></td>
            </tr>
            {editingStudentSheet === row.sheetId && <tr><td colSpan={6} className="border-t border-[#34413d] bg-[#101719] px-4 py-4"><div className="flex flex-col gap-3 sm:flex-row sm:items-end"><label className="block w-full max-w-xl text-xs font-medium text-[#dce5e0]">Pilih nama siswa<select className={`${inputClass} mt-1.5`} value={selectedStudentID} onChange={(event) => setSelectedStudentID(Number(event.target.value))}><option value={0}>Tidak ditautkan</option>{students.map((student) => <option key={student.id} value={student.id}>{student.fullName}{student.className ? ` · ${student.className}` : ''}</option>)}</select></label><button type="button" className={primaryButton} onClick={() => void saveStudentAssignment(row.sheetId)} disabled={savingStudentAssignment}>{savingStudentAssignment ? 'Menyimpan...' : 'Simpan siswa'}</button><button type="button" className={secondaryButton} onClick={() => openPage('students')}>Kelola data siswa</button></div>{students.length === 0 && <p className="mt-2 text-xs text-[#bdc9c4]">Belum ada siswa di daftar. Tambahkan siswa terlebih dahulu.</p>}</td></tr>}
            {detailSheetID === row.sheetId && <tr><td colSpan={6} className="border-t border-[#34413d] bg-[#101719] px-4 py-4">
              {detailLoadingID === row.sheetId ? <p className="text-xs text-[#c6efd1]" role="status">Memuat jawaban per nomor…</p> : detailError ? <p className="text-xs text-[#ffe0d0]" role="alert">{detailError}</p> : (detailsBySheet[row.sheetId] ?? []).length === 0 ? <p className="text-xs text-[#bdc9c4]" role="status">Belum ada data jawaban untuk lembar ini.</p> : <div className="overflow-x-auto">
                <table className="w-full border-collapse text-left text-xs">
                  <thead className="text-[#bdc9c4]"><tr><th className="px-3 py-2 font-medium">Nomor</th><th className="px-3 py-2 font-medium">Jawaban siswa</th><th className="px-3 py-2 font-medium">Status</th><th className="px-3 py-2 font-medium">Keyakinan</th><th className="px-3 py-2 font-medium">Catatan</th><th className="px-3 py-2 font-medium">Tindakan</th></tr></thead>
                  <tbody>{detailsBySheet[row.sheetId].map((answer) => {
                    const answerKey = `${row.sheetId}-${answer.sectionCode}-${answer.questionNumber}-${answer.subquestionNumber}`
                    const isEditing = editingAnswer?.sheetID === row.sheetId && editingAnswer.answer.sectionCode === answer.sectionCode && editingAnswer.answer.questionNumber === answer.questionNumber && editingAnswer.answer.subquestionNumber === answer.subquestionNumber
                    const choices = answer.sectionCode === 'A' ? ['A', 'B', 'C', 'D', 'E'] : answer.sectionCode === 'B' ? ['1', '2', '3', '4', '5'] : ['1', '2']
                    const labels = answer.sectionCode === 'C' ? categoryChoices(answer.questionNumber) : choices
                    return <Fragment key={answerKey}>
                      <tr className="border-t border-[#34413d] align-top">
                        <td className="whitespace-nowrap px-3 py-2 font-mono text-[#e1eae5]">{answer.sectionCode}-{answer.questionNumber}{answer.subquestionNumber ? `.${answer.subquestionNumber}` : ''}</td>
                        <td className="px-3 py-2 text-[#e1eae5]">{answer.selectedAnswers?.join(', ') || 'Kosong'}</td>
                        <td className={`whitespace-nowrap px-3 py-2 ${answer.readingStatus === 'review' ? 'text-[#f1ddb9]' : answer.readingStatus === 'blank' ? 'text-[#bdc9c4]' : 'text-[#c6efd1]'}`}>{answer.readingStatus === 'review' ? 'Perlu verifikasi' : answer.readingStatus === 'blank' ? 'Kosong' : 'Terbaca'}</td>
                        <td className="whitespace-nowrap px-3 py-2 font-mono text-[#dce5e0]">{Math.round(answer.confidence * 100)}%</td>
                        <td className="min-w-40 px-3 py-2 leading-5 text-[#bdc9c4]">{answer.reason || '-'}</td>
                        <td className="px-3 py-2"><button type="button" className={`${secondaryButton} !min-h-9 !px-3 !py-1.5`} onClick={() => isEditing ? setEditingAnswer(null) : startAnswerCorrection(row.sheetId, answer)} aria-expanded={isEditing}>{isEditing ? 'Batal' : 'Perbaiki'}</button></td>
                      </tr>
                      {isEditing && <tr className="border-t border-[#34413d] bg-[#151e20]"><td colSpan={6} className="px-3 py-4"><div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(260px,0.7fr)]">
                        <fieldset><legend className="text-xs font-semibold text-[#e1eae5]">Pilih jawaban sesuai pemeriksaan manual</legend><div className="mt-3 flex flex-wrap gap-2">{choices.map((choice, index) => { const checked = manualSelections.includes(choice); const label = labels[index] ?? `Pilihan ${choice}`; return <label key={choice} className={`flex min-h-11 cursor-pointer items-center gap-2 border px-3 py-2 text-xs ${checked ? 'border-[#9edbb2] bg-[#1d3028] text-[#e1f5e7]' : 'border-[#71817b] bg-[#101719] text-[#dce5e0]'}`}><input type={answer.sectionCode === 'B' ? 'checkbox' : 'radio'} name={`manual-${answerKey}`} checked={checked} onChange={() => setManualSelections((current) => answer.sectionCode === 'B' ? (checked ? current.filter((item) => item !== choice) : [...current, choice]) : [choice])} />{answer.sectionCode === 'C' ? label : answer.sectionCode === 'B' ? `Pilihan ${choice}` : choice}</label>})}<button type="button" className={`${secondaryButton} !min-h-11 !px-3 !py-2 !text-xs`} onClick={() => setManualSelections([])}>Tandai kosong</button></div><p className="mt-2 text-[11px] text-[#bdc9c4]">MCMA dapat memilih lebih dari satu jawaban.</p></fieldset>
                        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-1"><label className="block text-xs font-medium text-[#dce5e0]">Nama petugas<input className={`${inputClass} mt-1.5`} maxLength={160} value={manualActor} onChange={(event) => setManualActor(event.target.value)} /></label><label className="block text-xs font-medium text-[#dce5e0]">Catatan perbaikan (opsional)<input className={`${inputClass} mt-1.5`} maxLength={500} value={manualReason} onChange={(event) => setManualReason(event.target.value)} placeholder="Contoh: jawaban dicocokkan dengan scan" /></label><div className="flex flex-wrap gap-2 sm:col-span-2 lg:col-span-1"><button type="button" className={primaryButton} onClick={() => void saveAnswerCorrection()} disabled={savingManualAnswer || !manualActor.trim()}>{savingManualAnswer ? 'Menyimpan...' : 'Simpan perbaikan'}</button><button type="button" className={secondaryButton} onClick={() => setEditingAnswer(null)} disabled={savingManualAnswer}>Batal</button></div></div>
                      </div></td></tr>}
                    </Fragment>
                  })}</tbody>
                </table>
              </div>}
            </td></tr>}
          </Fragment>)}</tbody>
        </table>
      </div>}
    </div>
  </section>
}

function OMRReadings({ answers }: { answers: { sectionCode: string; questionNumber: number; subquestionNumber: number; selectedAnswers: string[]; readingStatus: string; confidence: number; reason: string; options: { optionCode: string; optionLabel: string; markScore: number; marked: boolean; uncertain: boolean }[] }[] }) {
  const reviewCount = answers.filter((answer) => answer.readingStatus === 'review').length
  const blankCount = answers.filter((answer) => answer.readingStatus === 'blank').length
  if (answers.length === 0) return <p className="mt-5 border border-[#71817b] bg-[#101719] p-4 text-xs leading-5 text-[#bdc9c4]" role="status">File scan tersimpan, tetapi hasil pembacaan OMR belum ada. Impor ulang scan untuk menghasilkan pembacaan.</p>
  return <section className="mt-5 border border-[#71817b] bg-[#101719]" aria-labelledby="omr-reading-heading">
    <div className="border-b border-[#71817b] px-4 py-3"><div className="flex flex-wrap items-center justify-between gap-2"><h4 id="omr-reading-heading" className="text-sm font-semibold text-[#e1eae5]">Pembacaan OMR awal</h4><span className="font-mono text-[10px] text-[#c6efd1]">{answers.length} ITEM · {reviewCount} VERIFIKASI · {blankCount} KOSONG</span></div><p className="mt-1 text-xs leading-5 text-[#bdc9c4]">Hasil memakai ambang awal pada template draft. Cocokkan dengan scan dan overlay sebelum digunakan.</p></div>
    <div className="max-h-[420px] overflow-auto"><table className="w-full border-collapse text-left text-xs"><thead className="sticky top-0 bg-[#1b2727] text-[#dce5e0]"><tr><th className="px-3 py-2 font-medium">Soal</th><th className="px-3 py-2 font-medium">Terbaca</th><th className="px-3 py-2 font-medium">Status</th><th className="px-3 py-2 font-medium">Keyakinan</th><th className="px-3 py-2 font-medium">Alasan</th></tr></thead><tbody>{answers.map((answer) => { const status = answer.readingStatus === 'read' ? 'Terbaca' : answer.readingStatus === 'blank' ? 'Kosong' : 'Perlu verifikasi'; const statusClass = answer.readingStatus === 'read' ? 'text-[#c6efd1]' : answer.readingStatus === 'blank' ? 'text-[#bdc9c4]' : 'text-[#f1ddb9]'; const label = answer.selectedAnswers.map((code) => answer.options.find((option) => option.optionCode === code)?.optionLabel ?? code).join(', ') || '?'; return <tr key={`${answer.sectionCode}-${answer.questionNumber}-${answer.subquestionNumber}`} className="border-t border-[#34413d] align-top"><td className="whitespace-nowrap px-3 py-2 font-mono text-[#e1eae5]">{answer.sectionCode}-{answer.questionNumber}{answer.subquestionNumber ? `.${answer.subquestionNumber}` : ''}</td><td className="px-3 py-2 text-[#e1eae5]">{label}</td><td className={`whitespace-nowrap px-3 py-2 ${statusClass}`}>{status}</td><td className="px-3 py-2 font-mono text-[#dce5e0]">{Math.round(answer.confidence * 100)}%</td><td className="min-w-48 px-3 py-2 leading-5 text-[#bdc9c4]">{answer.reason}</td></tr>})}</tbody></table></div>
  </section>
}

function OMRLearningPage() {
  const [exams, setExams] = useState<Exam[]>([])
  const [selectedExam, setSelectedExam] = useState(0)
  const [rows, setRows] = useState<OMRLearningStatus[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  useEffect(() => {
    let active = true
    Promise.all([Management.ListExams(''), Management.GetOMRLearningStatus()])
      .then(([examRows, statusRows]) => {
        if (!active) return
        const availableExams = examRows ?? []
        setExams(availableExams)
        setRows(statusRows ?? [])
        setSelectedExam((current) => current || availableExams[0]?.id || 0)
      })
      .catch((cause: Error) => { if (active) setError(cause.message || 'Status pembelajaran tidak dapat dimuat.') })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [])
  const sectionRows = rows.filter((row) => row.examId === selectedExam)
  const corrections = sectionRows.reduce((sum, row) => sum + row.corrections, 0)
  const examples = sectionRows.reduce((sum, row) => sum + row.samples, 0)
  const sheetCount = sectionRows.reduce((max, row) => Math.max(max, row.sheets), 0)
  const activeCount = sectionRows.filter((row) => row.active).length
  const labels: Record<string, string> = { A: 'PG single', B: 'PG campuran', C: 'Kompleks' }
  return <div className="mx-auto max-w-[1320px] px-4 py-7 md:px-9 md:py-10">
    <PageHeading kicker="SISTEM · PEMBELAJARAN LOKAL" title="Pembelajaran OMR" description="Lihat jumlah koreksi terkonfirmasi yang menjadi contoh pembelajaran. Model hanya dipakai setelah evaluasi pada lembar terpisah memenuhi ambang." />
    {error && <p className="mb-5 border border-[#e2a29b] bg-[#351f1d] p-3 text-sm text-[#ffe2df]" role="alert">{error}</p>}
    <section className="mb-5 border border-[#71817b] bg-[#151e20] p-4 md:p-5" aria-label="Pilih ujian untuk melihat pembelajaran">
      <label className="block max-w-xl text-xs font-semibold text-[#e1eae5]">Ujian
        <select className={`${inputClass} mt-2`} value={selectedExam} onChange={(event) => setSelectedExam(Number(event.target.value))} disabled={exams.length === 0}>
          {exams.map((exam) => <option key={exam.id} value={exam.id}>{exam.name} · {exam.subject} · {exam.className}</option>)}
        </select>
      </label>
    </section>
    {loading ? <p className="border border-[#71817b] bg-[#151e20] p-5 text-sm text-[#bdc9c4]" role="status">Memuat catatan pembelajaran…</p> : exams.length === 0 ? <p className="border border-[#71817b] bg-[#151e20] p-5 text-sm text-[#bdc9c4]">Belum ada ujian untuk ditampilkan.</p> : <>
      <section className="grid border-l border-t border-[#71817b] sm:grid-cols-3" aria-label="Ringkasan contoh pembelajaran">
        {[{ label: 'Respons dikoreksi', value: corrections, note: 'Koreksi terkonfirmasi petugas' }, { label: 'Contoh opsi', value: examples, note: 'Pilihan bertanda dan kosong' }, { label: 'Lembar sumber', value: sheetCount, note: 'Lembar berbeda yang dikoreksi' }].map((item) => <div key={item.label} className="min-h-[126px] border-b border-r border-[#71817b] bg-[#151e20] p-4 md:p-5"><p className="text-xs text-[#c1cdc8]">{item.label}</p><p className="mt-3 font-mono text-3xl font-medium text-[#c6efd1]">{item.value}</p><p className="mt-2 text-[11px] text-[#b0beb8]">{item.note}</p></div>)}
      </section>
      <section className="mt-6 border border-[#71817b] bg-[#151e20]" aria-labelledby="learning-state-heading">
        <div className="border-b border-[#71817b] px-4 py-4 md:px-5"><p className="font-mono text-[10px] tracking-[0.12em] text-[#bac7c2]">STATUS MODEL</p><h3 id="learning-state-heading" className="mt-2 text-base font-medium text-[#e6eee9]">{activeCount ? `Aktif pada ${activeCount} dari 3 bagian` : 'Belum digunakan untuk membaca scan'}</h3><p className="mt-2 max-w-3xl text-xs leading-5 text-[#bdc9c4]">{sectionRows.find((row) => !row.active)?.reason ?? 'Model yang lolos hanya menangani prediksi berkeyakinan tinggi; jawaban meragukan tetap masuk verifikasi.'}</p></div>
        <div className="divide-y divide-[#34413d]">{sectionRows.map((row) => <div key={row.sectionCode} className="grid gap-2 px-4 py-3 text-sm sm:grid-cols-[minmax(150px,0.7fr)_1fr_auto] sm:items-center md:px-5"><span className="font-medium text-[#e1eae5]">Bagian {row.sectionCode} · {labels[row.sectionCode] ?? row.sectionCode}</span><span className="text-xs text-[#bdc9c4]">{row.corrections} respons · {row.samples} contoh opsi · {row.sheets} lembar</span><span className={`text-xs ${row.active ? 'text-[#c6efd1]' : 'text-[#f1ddb9]'}`}>{row.active ? `Aktif · ${Math.round(row.balancedAccuracy * 100)}% akurasi seimbang` : 'Menunggu data cukup'}</span></div>)}</div>
      </section>
    </>}
  </div>
}

function ComingSoon({ pageLabel, openPage }: { pageLabel: string; openPage: (page: Page) => void }) {
  return <section className="mx-auto flex min-h-[calc(100vh-69px)] max-w-[920px] flex-col justify-center px-4 py-12 md:px-9" aria-labelledby="page-title"><p className="font-mono text-[11px] tracking-[0.15em] text-[#b4ebc5]">FASE BERIKUTNYA</p><h2 id="page-title" className="mt-3 text-3xl font-medium tracking-tight text-[#f3f3e9]">{pageLabel}</h2><p className="mt-3 max-w-lg text-sm leading-6 text-[#bdc9c4]">Fitur ini belum tersedia. Pemindaian dan pemrosesan jawaban dibangun pada fase berikutnya.</p><div className="mt-8 max-w-lg border border-[#71817b] bg-[#151e20] p-5"><span className="font-mono text-[10px] tracking-[0.12em] text-[#f4d39c]">BELUM TERSEDIA</span><p className="mt-2 text-sm text-[#e1eae5]">Belum ada data atau tindakan pada halaman ini.</p><button className={`${secondaryButton} mt-5`} onClick={() => openPage('dashboard')}>Kembali ke dashboard</button></div></section>
}

export default App
