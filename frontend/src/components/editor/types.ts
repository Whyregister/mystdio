export type EditorFontStyle = 'sans' | 'serif'
export type EditorMode = 'wysiwyg' | 'source'

export interface MarkdownEditorHandle {
  toggleBold(): void
  cycleHeading(): void
  toggleTaskList(): void
  toggleCodeBlock(): void
  focus(): void
}
