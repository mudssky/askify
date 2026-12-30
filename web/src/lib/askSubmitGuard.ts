import './askSubmitGuard.css'
import { t } from '../i18n'
import { type AskAnswersMap, getAskProgress } from './ask'
import type { AskQuestion } from './types'

/**
 * 主窗口和无 React 的桌面弹窗共用原生模态框。每个答题会话至多有一个确认，
 * 切换条目或替换草稿时 reset，旧确认不得提交或移动新会话的题号。
 */
export function createAskSubmitGuard() {
  let active: HTMLDialogElement | null = null

  function reset() {
    active?.close()
    active = null
  }

  async function allow(
    questions: AskQuestion[],
    answers: AskAnswersMap,
    returnTo: (index: number) => void,
  ): Promise<boolean> {
    const { answered, missing } = getAskProgress(questions, answers)
    if (active || answered === 0) {
      return false
    }
    if (missing.length === 0) {
      return true
    }

    const dialog = document.createElement('dialog')
    active = dialog
    dialog.className = 'askify-partial-confirm'
    const title = document.createElement('h2')
    title.textContent = t('ask.partialTitle', { count: missing.length })
    dialog.setAttribute('aria-label', title.textContent)
    const progress = document.createElement('p')
    progress.textContent = t('ask.partialProgress', { answered, total: questions.length })
    const list = document.createElement('ul')
    for (const index of missing) {
      const row = document.createElement('li')
      row.textContent = t('ask.missingQuestion', {
        index: index + 1,
        question: questions[index].question,
      })
      list.appendChild(row)
    }
    const hint = document.createElement('p')
    hint.textContent = t('ask.partialConsequence')
    const actions = document.createElement('div')
    const back = document.createElement('button')
    back.type = 'button'
    back.textContent = t('ask.returnToAnswers')
    back.autofocus = true
    back.onclick = () => dialog.close()
    const submit = document.createElement('button')
    submit.type = 'button'
    submit.textContent = t('ask.submitAnyway')
    submit.onclick = () => dialog.close('submit')
    actions.append(back, submit)
    dialog.append(title, progress, list, hint, actions)
    // 避免 Enter、Esc、切题等快捷键穿透至底层 Ask。
    dialog.onkeydown = (event) => {
      event.stopPropagation()
      if (event.key === 'Enter' && event.repeat) {
        event.preventDefault()
      }
    }
    document.body.appendChild(dialog)
    return new Promise<boolean>((resolve) => {
      dialog.onclose = () => {
        dialog.remove()
        if (active !== dialog) {
          resolve(false)
          return
        }
        active = null
        const confirmed = dialog.returnValue === 'submit'
        if (!confirmed) {
          returnTo(missing[0])
        }
        resolve(confirmed)
      }
      dialog.showModal()
    })
  }

  return { allow, reset }
}
