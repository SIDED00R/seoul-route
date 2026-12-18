class GuideLandmark {
  const GuideLandmark({required this.name});

  factory GuideLandmark.fromJson(Map<String, dynamic> json) =>
      GuideLandmark(name: json['name'] as String);

  final String name;
}
