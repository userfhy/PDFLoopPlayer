export async function withPlaybackTimeout<T>(
  work: PromiseLike<T>,
  ms: number,
  message: () => string,
  cancel?: () => void
): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined
  try {
    return await Promise.race([
      work,
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => {
          reject(new Error(message()))
          cancel?.()
        }, ms)
      })
    ])
  } finally {
    clearTimeout(timer)
  }
}
