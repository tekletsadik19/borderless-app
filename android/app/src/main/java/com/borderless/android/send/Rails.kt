package com.borderless.android.send

/** The closed set of receiving rails, same order and names as iOS `PayoutRail`. Provider names are proper nouns. */
enum class PayoutRail(val label: String, val hasAccountLookup: Boolean = true) {
    Telebirr("telebirr"), Mpesa("M-Pesa"), Kacha("Kacha"), Yaya("Yaya"), Bank("Bank"), CbeBirr("CBE Birr"),
    CashPickup("Cash pickup", hasAccountLookup = false),
}

/** Cash-pickup agent locations (#45), same list as iOS `CashPickupLocation`. */
enum class CashPickupLocation(val label: String) {
    AddisAbabaBole("Addis Ababa – Bole"), AddisAbabaMerkato("Addis Ababa – Merkato"), Adama("Adama"),
    BahirDar("Bahir Dar"), Hawassa("Hawassa"), Mekelle("Mekelle");

    /** The wire value stored as the recipient's account reference, e.g. `addisAbabaBole`. */
    val id: String get() = name.replaceFirstChar { it.lowercase() }

    companion object { fun fromId(id: String) = entries.firstOrNull { it.id == id } }
}
