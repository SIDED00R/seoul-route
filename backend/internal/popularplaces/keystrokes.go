package popularplaces

import (
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/shops"
)

const (
	firstSyllable = '가'
	lastSyllable  = '힣'
	vowelCount    = 21
	finalCount    = 28
)

var (
	initials = []rune("ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ")
	vowels   = []rune("ㅏㅐㅑㅒㅓㅔㅕㅖㅗㅘㅙㅚㅛㅜㅝㅞㅟㅠㅡㅢㅣ")
	finals   = []rune("ㄱㄲㄳㄴㄵㄶㄷㄹㄺㄻㄼㄽㄾㄿㅀㅁㅂㅄㅅㅆㅇㅈㅊㅋㅌㅍㅎ")
	// 두벌식에서 두 번에 나눠 누르는 낱자.
	splitJamo = map[rune]string{
		'ㅘ': "ㅗㅏ", 'ㅙ': "ㅗㅐ", 'ㅚ': "ㅗㅣ", 'ㅝ': "ㅜㅓ", 'ㅞ': "ㅜㅔ", 'ㅟ': "ㅜㅣ", 'ㅢ': "ㅡㅣ",
		'ㄳ': "ㄱㅅ", 'ㄵ': "ㄴㅈ", 'ㄶ': "ㄴㅎ", 'ㄺ': "ㄹㄱ", 'ㄻ': "ㄹㅁ", 'ㄼ': "ㄹㅂ", 'ㄽ': "ㄹㅅ", 'ㄾ': "ㄹㅌ",
		'ㄿ': "ㄹㅍ", 'ㅀ': "ㄹㅎ", 'ㅄ': "ㅂㅅ",
	}
)

// toKeystrokes 는 text 를 두벌식 자판으로 누른 낱자 순서로 바꾼다(공백·대소문자 무시). 조합 중인 글자는 다음 글자의 첫소리를
// 받침으로 달고 있어("타임슼" → 타임스퀘어) 글자끼리는 앞부분이 맞지 않는다.
func toKeystrokes(text string) string {
	var builder strings.Builder
	press := func(jamo rune) {
		if split, ok := splitJamo[jamo]; ok {
			builder.WriteString(split)
			return
		}
		builder.WriteRune(jamo)
	}
	for _, letter := range shops.Key(text) {
		if letter < firstSyllable || letter > lastSyllable {
			press(letter)
			continue
		}
		offset := int(letter - firstSyllable)
		press(initials[offset/(vowelCount*finalCount)])
		press(vowels[offset/finalCount%vowelCount])
		if final := offset % finalCount; final > 0 {
			press(finals[final-1])
		}
	}
	return builder.String()
}
