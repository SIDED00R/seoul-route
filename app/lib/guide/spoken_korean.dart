const _digits = ['영', '일', '이', '삼', '사', '오', '육', '칠', '팔', '구'];
const _nativeOnes = ['', '한', '두', '세', '네', '다섯', '여섯', '일곱', '여덟', '아홉'];
const _nativeTens = ['', '열', '스물', '서른', '마흔', '쉰', '예순', '일흔', '여든', '아흔'];

final _numberWithUnit = RegExp(r'(\d+)(정거장|시간|시(?=\s|에|$)|m(?![a-zA-Z]))?');
final _hyphenBetweenDigits = RegExp(r'(?<=\d)-(?=\d)');

/// 안내 문장의 숫자와 기호를 읽는 대로 한글로 푼다("3정거장" 은 "세 정거장", "120m" 는 "백이십 미터"). 앱에 담은 목소리의
/// 모델은 받은 글자를 그대로 읽어 "3정거장" 을 "삼정거장" 으로 읽는다.
String spellSpokenKorean(String text) => text
    .replaceAll(' · ', ', ')
    .replaceAll(_hyphenBetweenDigits, ' 다시 ')
    .replaceAll(RegExp(r'4[.·]19'), '사일구') // 4·19민주묘지역
    .replaceAll(RegExp(r'N(?=\d)'), '엔 ') // 심야버스 N26
    .replaceAll(RegExp(r'M(?=\d)'), '엠 ') // 광역버스 M4101
    .replaceAllMapped(_numberWithUnit, (match) {
      final digits = match[1]!;
      final number = int.parse(digits);
      return switch (match[2]) {
        '정거장' => '${_spellCount(number)} 정거장',
        '시간' => '${_spellCount(number)} 시간',
        '시' when number >= 1 && number <= 12 => '${_spellCount(number)} 시',
        '시' => '${_spellNumber(digits)} 시',
        'm' => '${_spellNumber(digits)} 미터',
        _ => _spellNumber(digits),
      };
    });

/// 물건을 세는 말로 읽는다(한, 두, 스무). 100 부터는 세는 말이 없어 숫자로 읽는다.
String _spellCount(int number) {
  if (number < 1 || number > 99) return _spellNumber('$number');
  if (number == 20) return '스무';
  return _nativeTens[number ~/ 10] + _nativeOnes[number % 10];
}

/// 숫자를 자릿값으로 읽는다("402" 는 "사백이"). 0 으로 시작하거나 여덟 자리를 넘으면 한 자리씩 읽는다("08" 은 "공팔").
String _spellNumber(String digits) {
  if (digits == '0') return '영';
  if (digits.startsWith('0') || digits.length > 8) {
    return digits
        .split('')
        .map((digit) => digit == '0' ? '공' : _digits[int.parse(digit)])
        .join();
  }
  final number = int.parse(digits);
  final tenThousands = number ~/ 10000;
  return [
    if (tenThousands > 0)
      '${tenThousands == 1 ? '' : _spellBelowTenThousand(tenThousands)}만',
    if (number % 10000 > 0) _spellBelowTenThousand(number % 10000),
  ].join(' ');
}

String _spellBelowTenThousand(int number) {
  final spelled = StringBuffer();
  for (final (unit, name) in const [
    (1000, '천'),
    (100, '백'),
    (10, '십'),
    (1, ''),
  ]) {
    final digit = number ~/ unit % 10;
    if (digit == 0) continue;
    if (digit > 1 || unit == 1) spelled.write(_digits[digit]);
    spelled.write(name);
  }
  return spelled.toString();
}
